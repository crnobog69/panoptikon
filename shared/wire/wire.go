// Package wire is what Iris and Argus say to each other.
package wire

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"time"
)

// Port is where Argus listens unless told otherwise; the connect code leaves it out then.
const Port = 7373

// Slot is the length of one measurement row in seconds.
const Slot = 10

// Keys of the two targets every location has. Other targets use their address as the key.
const (
	KeyRouter = "router"
	KeyISP    = "isp"
)

type Target struct {
	Key  string `json:"key"`
	Addr string `json:"addr"`
	Name string `json:"name,omitempty"`
}

// Row is one target during one slot.
type Row struct {
	Key  string  `json:"k"`
	Sent int     `json:"s"`
	Lost int     `json:"l,omitempty"`
	Min  float64 `json:"mn,omitempty"`
	Avg  float64 `json:"av,omitempty"`
	Max  float64 `json:"mx,omitempty"`
	// Jitter is the sum of the differences between neighbouring pings, Pairs how many there were.
	Jitter float64 `json:"j,omitempty"`
	Pairs  int     `json:"jn,omitempty"`
	// Pings is every one that came back, in ms.
	Pings []float64 `json:"ms,omitempty"`
}

// Batch is everything measured in one slot.
type Batch struct {
	T        int64  `json:"t"` // unix time at the start of the slot
	Router   string `json:"r"` // MAC address of the router the machine was behind
	Rows     []Row  `json:"p"`
	Gamemode bool   `json:"g,omitempty"`
	RX       uint64 `json:"rx,omitempty"` // bytes during the slot
	TX       uint64 `json:"tx,omitempty"`
}

type Net struct {
	Router  string `json:"router"`
	Gateway string `json:"gateway"`
	Link    string `json:"link"`
	ASN     string `json:"asn,omitempty"`
	Org     string `json:"org,omitempty"`
	Hop     string `json:"hop,omitempty"`
	MAC     string `json:"mac,omitempty"` // of the adapter this machine uses
}

type Trace struct {
	T      int64  `json:"t"`
	Router string `json:"router"`
	Tool   string `json:"tool"`
	Text   string `json:"text"`
}

type Speed struct {
	ID       string  `json:"id"`
	T        int64   `json:"t"`
	Router   string  `json:"router"`
	Down     float64 `json:"down,omitempty"`
	Up       float64 `json:"up,omitempty"`
	Ping     float64 `json:"ping,omitempty"`
	PingDown float64 `json:"ping_down,omitempty"`
	PingUp   float64 `json:"ping_up,omitempty"`
	Error    string  `json:"error,omitempty"`
}

// Live is a speed test that is still running, for the page to follow.
type Live struct {
	ID    string    `json:"id,omitempty"`
	Phase string    `json:"phase"` // ping, down, up
	Ping  float64   `json:"ping,omitempty"`
	Down  float64   `json:"down,omitempty"` // Mbit/s now; once its phase is over, the result
	Up    float64   `json:"up,omitempty"`
	Downs []float64 `json:"downs,omitempty"` // the same, every LiveStep since the phase began
	Ups   []float64 `json:"ups,omitempty"`
}

// LiveStep is the time between two points of a running speed test.
const LiveStep = 250 * time.Millisecond

// Report is sent by Iris; Orders is the answer.
type Report struct {
	Now      int64   `json:"now"`
	Version  string  `json:"version"`
	Host     string  `json:"host"`
	OS       string  `json:"os"`
	Net      Net     `json:"net"`
	Gamemode bool    `json:"gamemode"`
	Batches  []Batch `json:"batches,omitempty"`
	Traces   []Trace `json:"traces,omitempty"`
	Speed    []Speed `json:"speed,omitempty"`
	Power    *Power  `json:"power,omitempty"`
}

// Power is what a machine says about being turned off from Argus.
type Power struct {
	Allowed bool   `json:"allowed"`         // its own user said yes, on the machine
	Until   int64  `json:"until,omitempty"` // it goes off at this moment
	Error   string `json:"error,omitempty"`
}

type Orders struct {
	Name     string   `json:"name"`               // what the user calls this device
	Targets  []Target `json:"targets"`            // besides the router and the provider
	ISP      string   `json:"isp,omitempty"`      // address to use for the provider instead of the detected one
	Programs []string `json:"programs"`           // Gamemode goes on while one of these runs
	Speed    string   `json:"speed,omitempty"`    // run a speed test now and send it back with this id
	Version  string   `json:"version"`            // the Iris this Argus carries
	Update   bool     `json:"update,omitempty"`   // install it now
	TurnOff  bool     `json:"turn_off,omitempty"` // in a minute, if the machine allows it
	KeepOn   bool     `json:"keep_on,omitempty"`  // forget the last TurnOff
}

type Connect struct {
	Code    string `json:"code"`
	Secret  string `json:"secret"`
	Host    string `json:"host"`
	OS      string `json:"os"`
	Version string `json:"version"`
}

type ConnectReply struct {
	State string `json:"state"` // waiting, ok, refused
	Name  string `json:"name,omitempty"`
}

var codeForm = regexp.MustCompile(`^(\d{8}-\d{4})-(\d+\.\d+\.\d+\.\d+)(?::(\d+))?$`)

// ParseCode splits "20261220-2244-100.101.102.103" into the code and the address of Argus.
func ParseCode(s string) (code, server string, err error) {
	m := codeForm.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", "", fmt.Errorf("код треба да изгледа овако: 20261220-2244-100.101.102.103")
	}
	if _, err := netip.ParseAddr(m[2]); err != nil {
		return "", "", fmt.Errorf("%s није исправна адреса", m[2])
	}
	port := m[3]
	if port == "" {
		port = fmt.Sprint(Port)
	}
	return m[1], m[2] + ":" + port, nil
}

// OnTailscale tells whether an address belongs to a Tailscale network.
func OnTailscale(a netip.Addr) bool {
	a = a.Unmap()
	return tail4.Contains(a) || tail6.Contains(a)
}

var tail4, tail6 = netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("fd7a:115c:a1e0::/48")
