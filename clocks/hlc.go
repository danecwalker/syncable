package clocks

import (
	"sync"
	"time"
)

type ClockCmp int

const (
	Less    ClockCmp = -1
	Equal   ClockCmp = 0
	Greater ClockCmp = 1
)

type HLCTime struct {
	mu      sync.Mutex
	Wall    int64
	Logical uint64
	Actor   string
}

type HLCTimeStamp struct {
	Wall    int64  `json:"wall"`
	Logical uint64 `json:"logical"`
	Actor   string `json:"actor"`
}

func physicalNow() int64 { return time.Now().UnixMilli() }

func (c *HLCTime) Tick() HLCTimeStamp {
	c.mu.Lock()
	defer c.mu.Unlock()

	pn := physicalNow()
	if pn > c.Wall {
		c.Wall = pn
		c.Logical = 0
	} else {
		c.Logical++
	}

	return HLCTimeStamp{
		Wall:    c.Wall,
		Logical: c.Logical,
		Actor:   c.Actor,
	}
}

func (a HLCTimeStamp) Compare(b HLCTimeStamp) ClockCmp {
	if a.Wall != b.Wall {
		if a.Wall < b.Wall {
			return Less
		}
		return Greater
	}
	if a.Logical != b.Logical {
		if a.Logical < b.Logical {
			return Less
		}
		return Greater
	}
	if a.Actor < b.Actor {
		return Less
	}
	if a.Actor > b.Actor {
		return Greater
	}
	return Equal
}

func (a *HLCTime) Update(b HLCTimeStamp) HLCTimeStamp {
	a.mu.Lock()
	defer a.mu.Unlock()

	pn := physicalNow()
	maxWall := max(a.Wall, max(b.Wall, pn))
	switch {
	case maxWall == a.Wall && maxWall == b.Wall:
		if a.Logical < b.Logical {
			a.Logical = b.Logical
		}
		a.Logical++
	case maxWall == a.Wall:
		a.Logical++
	case maxWall == b.Wall:
		a.Logical = b.Logical + 1
	default:
		a.Logical = 0
	}

	a.Wall = maxWall
	return HLCTimeStamp{
		Wall:    a.Wall,
		Logical: a.Logical,
		Actor:   a.Actor,
	}
}
