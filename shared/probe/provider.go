package probe

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const speedHost = "https://speed.cloudflare.com"

// Provider names the network behind the public address, e.g. "AS13335", "Cloudflare".
// Cloudflare's speed test page is asked first; the public Team Cymru DNS lists are the reserve.
func Provider(ctx context.Context) (asn, org string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{DialContext: dial4, TLSHandshakeTimeout: 5 * time.Second, DisableKeepAlives: true}}
	get := func(path string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", speedHost+path, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Referer", speedHost+"/")
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return nil, errors.New(res.Status)
		}
		return io.ReadAll(io.LimitReader(res.Body, 64<<10))
	}
	if b, e := get("/meta"); e == nil {
		var m struct {
			ASN any    `json:"asn"`
			Org string `json:"asOrganization"`
		}
		if json.Unmarshal(b, &m) == nil && m.Org != "" {
			if n, ok := m.ASN.(float64); ok {
				return "AS" + strconv.Itoa(int(n)), m.Org, nil
			}
		}
	}
	b, err := get("/cdn-cgi/trace")
	if err != nil {
		return "", "", err
	}
	var ip netip.Addr
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "ip="); ok {
			ip, _ = netip.ParseAddr(v)
		}
	}
	if !ip.Is4() {
		return "", "", errors.New("no public IPv4 address")
	}
	a := ip.As4()
	field := func(name string, i int) string {
		txt, e := net.DefaultResolver.LookupTXT(ctx, name)
		if e != nil || len(txt) == 0 {
			return ""
		}
		if f := strings.Split(txt[0], "|"); i < len(f) {
			return strings.TrimSpace(f[i])
		}
		return ""
	}
	num, _, _ := strings.Cut(field(netip.AddrFrom4([4]byte{a[3], a[2], a[1], a[0]}).String()+".origin.asn.cymru.com", 0), " ")
	if num == "" {
		return "", "", errors.New("the address is not in the ASN list")
	}
	org = field("AS"+num+".asn.cymru.com", 4)
	if name, rest, ok := strings.Cut(org, " - "); ok && name != "" {
		org, _, _ = strings.Cut(rest, ", ")
	}
	return "AS" + num, org, nil
}

func dial4(ctx context.Context, _, addr string) (net.Conn, error) {
	return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp4", addr)
}
