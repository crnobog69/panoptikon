package server

import (
	"database/sql"
	"math"
)

// spread counts pings by how long they took, in steps of 3.7 %, from 0.1 ms up to 1 s. That is
// enough to say what 95 or 99 of 100 pings stayed under, without keeping every single one.
type spread [256]int

var step = math.Log(10000) / 255

func (h *spread) put(ms float64) {
	if !(ms >= 0) { // also refuses what is not a number
		return
	}
	h[int(math.Round(math.Log(min(max(ms, 0.1), 1000)/0.1)/step))]++
}

func (h *spread) count() (n int) {
	for _, c := range h {
		n += c
	}
	return n
}

// under is the time that the given share of the pings did not go over.
func (h *spread) under(share float64) float64 {
	need, seen := int(math.Ceil(share*float64(h.count()))), 0
	for i, c := range h {
		if seen += c; c > 0 && seen >= need {
			return 0.1 * math.Exp(float64(i)*step)
		}
	}
	return 0
}

// pack writes only the steps that occur, two bytes each: the step and how many pings.
func (h *spread) pack() (b []byte) {
	for i, c := range h {
		if c > 0 {
			b = append(b, byte(i), byte(min(c, 255)))
		}
	}
	return b
}

func (h *spread) unpack(b []byte) {
	for ; len(b) >= 2; b = b[2:] {
		h[b[0]] += int(b[1])
	}
}

// spreadOut adds the pings of one row to those already counted in the same minute.
func spreadOut(tx *sql.Tx, dev, tgt, minute, router int64, pings []float64) error {
	var h spread
	var was []byte
	if err := tx.QueryRow(`SELECT counts FROM spread WHERE dev=? AND tgt=? AND t=? AND router=?`, dev, tgt, minute, router).Scan(&was); err != nil && err != sql.ErrNoRows {
		return err
	}
	h.unpack(was)
	for _, ms := range pings {
		h.put(ms)
	}
	_, err := tx.Exec(`INSERT OR REPLACE INTO spread VALUES(?,?,?,?,?)`, dev, tgt, minute, router, h.pack())
	return err
}
