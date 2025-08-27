package web

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/danecwalker/syncable/clocks"
	"github.com/danecwalker/syncable/repos"
	"github.com/danecwalker/syncable/types"
)

type HTTP struct {
	repo   repos.Repo
	logger *slog.Logger

	// Safety limits
	maxMutationsPerPush int
	maxPullLimit        uint64
	maxBodyBytes        int64
	rateLimiter         *rateLimiter
}

func NewHTTP(repo repos.Repo, logger *slog.Logger) *HTTP {
	return &HTTP{
		repo:                repo,
		logger:              logger,
		maxMutationsPerPush: 1000,
		maxPullLimit:        500,
		maxBodyBytes:        5 << 20,             // 5MB
		rateLimiter:         newLimiter(50, 100), // 50 rps, burst 100 (tune!)
	}
}

func (h *HTTP) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /push", h.pushHandler)
	mux.HandleFunc("POST /pull", h.pullHandler)
	return mux
}

func (h *HTTP) RegisterRoutes(mux *http.ServeMux) {
	// wrap our submux with middlewares
	chain := withAccessLog(h.logger,
		withTimeout(5*time.Second,
			withMaxBody(h.maxBodyBytes,
				withRateLimit(h.rateLimiter,
					withGzip(h.routes()),
				),
			),
		),
	)
	mux.Handle("/", withRequestID(chain))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, r *http.Request, status int, msg string) {
	writeJSON(w, status, types.ErrorResponse{Error: msg, Request: getReqID(r)})
}

func (h *HTTP) validateID(s string) bool {
	return s != "" && len(s) <= 256 && !strings.ContainsAny(s, " \t\r\n")
}

func (h *HTTP) pushHandler(w http.ResponseWriter, r *http.Request) {
	var req types.PushRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, "invalid json")
		return
	}
	if !h.validateID(req.ID) || !h.validateID(req.Collection) || !h.validateID(req.Tenant) {
		writeErr(w, r, http.StatusBadRequest, "missing/invalid id, collection, or tenant")
		return
	}
	if len(req.Mutations) == 0 {
		writeErr(w, r, http.StatusBadRequest, "mutations required")
		return
	}
	if len(req.Mutations) > h.maxMutationsPerPush {
		writeErr(w, r, http.StatusRequestEntityTooLarge, "too many mutations in one push")
		return
	}

	var acks, rejects []string

	for _, mut := range req.Mutations {
		if !h.validateID(mut.OpID) || mut.Path == "" {
			rejects = append(rejects, mut.OpID)
			continue
		}

		// Idempotency
		has, err := h.repo.HasMutation(r.Context(), nil, mut.OpID)
		if err != nil {
			writeErr(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		if has {
			acks = append(acks, mut.OpID)
			continue
		}

		// Assign LSN for this op
		nextLSN, err := h.repo.GetLSN(r.Context(), nil)
		if err != nil {
			writeErr(w, r, http.StatusInternalServerError, err.Error())
			return
		}

		// HLC compare per field
		mutTime := mut.HLC
		fieldTime, err := h.repo.GetFieldTime(r.Context(), nil, req.ID, req.Collection, req.Tenant, mut.Path)
		if err != nil && !errors.Is(err, repos.ErrNotFound) {
			writeErr(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		if err == nil && mutTime.Compare(fieldTime) == clocks.Less {
			_ = h.repo.InsertMutationMeta(r.Context(), nil, mut.OpID, req.Collection, req.Tenant, req.ID)
			rejects = append(rejects, mut.OpID)
			continue
		}

		// Apply deletion bit
		if err := h.repo.SetDeleted(r.Context(), nil, req.ID, req.Collection, req.Tenant, mut.Deleted); err != nil {
			writeErr(w, r, http.StatusInternalServerError, err.Error())
			return
		}

		// Apply value (if present)
		if len(mut.Delta) != 0 {
			var v any
			if err := json.Unmarshal(mut.Delta, &v); err != nil {
				// fallback: treat as string if client sent unquoted raw bytes
				v = string(mut.Delta)
			}
			if err := h.repo.SetField(r.Context(), nil, req.ID, req.Collection, req.Tenant, mut.Path, v); err != nil {
				writeErr(w, r, http.StatusInternalServerError, err.Error())
				return
			}
		}

		// Update field time & doc LSN, record op and bump global LSN
		if err := h.repo.SetFieldTime(r.Context(), nil, req.ID, req.Collection, req.Tenant, mut.Path, mutTime); err != nil {
			writeErr(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		if err := h.repo.SetLSN(r.Context(), nil, req.ID, req.Collection, req.Tenant, nextLSN); err != nil {
			writeErr(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		if err := h.repo.InsertMutationMeta(r.Context(), nil, mut.OpID, req.Collection, req.Tenant, req.ID); err != nil {
			writeErr(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		if err := h.repo.IncLSN(r.Context(), nil); err != nil {
			writeErr(w, r, http.StatusInternalServerError, err.Error())
			return
		}

		acks = append(acks, mut.OpID)
	}

	serverLSN, err := h.repo.GetLSN(r.Context(), nil)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, types.PushResponse{
		AckMutations: acks,
		Rejections:   rejects,
		LSN:          serverLSN,
	})
}

func (h *HTTP) pullHandler(w http.ResponseWriter, r *http.Request) {
	var req types.PullRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Tenant == "" {
		writeErr(w, r, http.StatusBadRequest, "tenant required")
		return
	}
	if req.Limit == 0 || req.Limit > h.maxPullLimit {
		req.Limit = h.maxPullLimit
	}

	records, err := h.repo.GetAll(r.Context(), nil, req.Collections, req.Tenant, req.LSN, req.Limit)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	serverLSN, err := h.repo.GetLSN(r.Context(), nil)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	// HasMore if we *might* have more newer records than we returned
	hasMore := false
	if uint64(len(records)) >= req.Limit {
		hasMore = true
	}

	writeJSON(w, http.StatusOK, types.PullResponse{
		Records: records,
		LSN:     serverLSN,
		HasMore: hasMore,
	})
}
