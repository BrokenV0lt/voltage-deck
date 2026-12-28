package main

// Hold and double-tap: turns presses and releases into "tap", "hold" or "double" for each key.
// Times are milliseconds on one clock (the app's). Keys without hold or double actions fire on press,
// exactly as before, so nothing feels slower unless you use the new actions.

const (
	HoldMs   = 450 // held this long: hold action
	DoubleMs = 280 // second press within this: double-tap action
)

type Gesture int

const (
	GestureTap Gesture = iota
	GestureHold
	GestureDouble
)

func (g Gesture) String() string {
	return [...]string{"tap", "hold", "double"}[g]
}

type Fire struct {
	Key int
	G   Gesture
}

type keyTrack struct {
	down       bool
	downAt     int64
	holdFired  bool
	tapPending bool // released once, waiting to see if a second press comes
	tapAt      int64
	second     bool // this press is the second of a double-tap
	hold, dbl  bool // what the key could do when it was pressed; a press that switches pages must not
	// pick up the new page's hold or double-tap on the way up
}

// Gestures tracks all keys. HasHold and HasDouble say which keys use those actions right now.
type Gestures struct {
	k         [NumKeys]keyTrack
	HasHold   func(i int) bool
	HasDouble func(i int) bool
}

func (g *Gestures) has(f func(int) bool, i int) bool { return f != nil && f(i) }

// Down handles a press.
func (g *Gestures) Down(i int, now int64) []Fire {
	if i < 0 || i >= NumKeys {
		return nil
	}
	t := &g.k[i]
	hold, dbl := g.has(g.HasHold, i), g.has(g.HasDouble, i)
	t.down, t.downAt, t.holdFired = true, now, false
	t.hold, t.dbl = hold, dbl
	if t.tapPending && dbl && now-t.tapAt <= DoubleMs {
		t.tapPending, t.second = false, true
		return []Fire{{i, GestureDouble}}
	}
	var out []Fire
	if t.tapPending { // too late for a double: the first tap stands
		t.tapPending = false
		out = append(out, Fire{i, GestureTap})
	}
	t.second = false
	if !hold && !dbl {
		out = append(out, Fire{i, GestureTap}) // plain key: fire right away
	}
	return out
}

// Up handles a release.
func (g *Gestures) Up(i int, now int64) []Fire {
	if i < 0 || i >= NumKeys || !g.k[i].down {
		return nil
	}
	t := &g.k[i]
	t.down = false
	hold, dbl := t.hold, t.dbl
	if t.holdFired || t.second || (!hold && !dbl) {
		t.second = false
		return nil
	}
	if hold && now-t.downAt >= HoldMs { // a hold that Tick hasn't seen yet
		t.holdFired = true
		return []Fire{{i, GestureHold}}
	}
	if dbl {
		t.tapPending, t.tapAt = true, now
		return nil
	}
	return []Fire{{i, GestureTap}}
}

// Tick fires holds and single taps whose waiting time is over.
func (g *Gestures) Tick(now int64) []Fire {
	var out []Fire
	for i := range g.k {
		t := &g.k[i]
		if t.down && !t.holdFired && !t.second && t.hold && now-t.downAt >= HoldMs {
			t.holdFired = true
			out = append(out, Fire{i, GestureHold})
		}
		if t.tapPending && now-t.tapAt > DoubleMs {
			t.tapPending = false
			out = append(out, Fire{i, GestureTap})
		}
	}
	return out
}

// NextDeadline is when Tick next has something to do (0 = nothing waiting).
func (g *Gestures) NextDeadline() int64 {
	var next int64
	take := func(t int64) {
		if next == 0 || t < next {
			next = t
		}
	}
	for i := range g.k {
		t := &g.k[i]
		if t.down && !t.holdFired && !t.second && t.hold {
			take(t.downAt + HoldMs)
		}
		if t.tapPending {
			take(t.tapAt + DoubleMs + 1)
		}
	}
	return next
}

// Reset forgets everything (page or profile changed, deck unplugged).
func (g *Gestures) Reset() { g.k = [NumKeys]keyTrack{} }
