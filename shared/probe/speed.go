package probe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"panoptikon/shared/wire"
)

// Speed is one test against speed.cloudflare.com: Mbit/s, and the ping to Cloudflare at
// rest and while the line is full.
type Speed struct {
	Down, Up               float64
	Ping, PingDown, PingUp float64
}

const (
	speedRest    = 3 * time.Second // ping before the line is full
	speedStreams = 6
	speedWarmup  = 2 * time.Second // TCP needs a moment to reach full speed; not counted
	speedCounted = 6 * time.Second
	downChunk    = 25_000_000 // Cloudflare refuses much larger single requests
	upChunk      = 5_000_000
)

// SpeedTest measures the line. It moves roughly 8 seconds of traffic in each direction.
// show is told every wire.LiveStep how far it has come; it must return at once.
func SpeedTest(ctx context.Context, show func(wire.Live)) (s Speed, err error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	l := wire.Live{Phase: "ping"}
	tell := func() {
		out := l
		out.Downs, out.Ups = slices.Clone(l.Downs), slices.Clone(l.Ups)
		show(out)
	}
	tell()
	target := netip.MustParseAddr("1.1.1.1")
	if s.Ping = medianPing(ctx, target, speedRest, func(ms float64) { l.Ping = ms; tell() }); s.Ping == 0 {
		return s, errors.New("Cloudflare не одговара")
	}
	l.Phase, l.Ping = "down", s.Ping
	if s.Down, s.PingDown, err = fill(ctx, target, download, func(v float64) { l.Down = v; l.Downs = append(l.Downs, v); tell() }); err != nil {
		return s, err
	}
	l.Phase, l.Down = "up", s.Down
	tell()
	time.Sleep(time.Second)
	s.Up, s.PingUp, err = fill(ctx, target, upload, func(v float64) { l.Up = v; l.Ups = append(l.Ups, v); tell() })
	return s, err
}

// medianPing pings for a while; each, when given, hears the median so far.
func medianPing(ctx context.Context, dst netip.Addr, d time.Duration, each func(ms float64)) float64 {
	var v []float64
	for end := time.Now().Add(d); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(150 * time.Millisecond) {
		if r := Ping(dst, time.Second); r.Status == OK {
			i, _ := slices.BinarySearch(v, r.Millis())
			v = slices.Insert(v, i, r.Millis())
			if each != nil {
				each(v[len(v)/2])
			}
		}
	}
	if len(v) == 0 {
		return 0
	}
	return v[len(v)/2]
}

// watch reports the speed of the last second until ctx ends.
func watch(ctx context.Context, bytes *atomic.Int64, show func(mbit float64)) {
	const back = int(time.Second / wire.LiveStep)
	type point struct {
		at time.Time
		n  int64
	}
	seen := []point{{time.Now(), 0}}
	t := time.NewTicker(wire.LiveStep)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			now := point{time.Now(), bytes.Load()}
			from := seen[max(0, len(seen)-back)]
			seen = append(seen, now)
			show(float64(now.n-from.n) * 8 / now.at.Sub(from.at).Seconds() / 1e6)
		}
	}
}

// fill keeps the line full in one direction and measures speed and ping meanwhile.
func fill(ctx context.Context, dst netip.Addr, stream func(context.Context, *http.Client, *atomic.Int64) error, show func(mbit float64)) (mbit, ping float64, err error) {
	run, stop := context.WithTimeout(ctx, speedWarmup+speedCounted)
	defer stop()
	var bytes atomic.Int64
	var wg sync.WaitGroup
	var once sync.Once
	var first error
	for range speedStreams {
		wg.Go(func() {
			// a transport of its own per stream, so HTTP/2 does not fold them into one connection
			tr := &http.Transport{DialContext: dial4, TLSHandshakeTimeout: 5 * time.Second, ReadBufferSize: 64 << 10, WriteBufferSize: 64 << 10}
			defer tr.CloseIdleConnections()
			c := &http.Client{Transport: tr}
			for run.Err() == nil {
				if e := stream(run, c, &bytes); e != nil && run.Err() == nil {
					once.Do(func() { first = e })
					return
				}
			}
		})
	}
	wg.Go(func() { watch(run, &bytes, show) })
	select {
	case <-run.Done():
	case <-time.After(speedWarmup):
	}
	from, start := bytes.Load(), time.Now()
	ping = medianPing(run, dst, speedCounted-500*time.Millisecond, nil)
	<-run.Done()
	moved, took := bytes.Load()-from, time.Since(start)
	wg.Wait()
	if moved == 0 {
		if first == nil {
			first = errors.New("нема протока")
		}
		return 0, 0, first
	}
	return float64(moved) * 8 / took.Seconds() / 1e6, ping, nil
}

func refused(res *http.Response) error {
	if res.StatusCode == http.StatusTooManyRequests {
		return errors.New("Cloudflare тренутно одбија мерење (429)")
	}
	return fmt.Errorf("Cloudflare је вратио %d", res.StatusCode)
}

func download(ctx context.Context, c *http.Client, n *atomic.Int64) error {
	req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/__down?bytes=%d", speedHost, downChunk), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Referer", speedHost+"/")
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return refused(res)
	}
	_, err = io.Copy(io.Discard, io.TeeReader(res.Body, count{n}))
	return err
}

func upload(ctx context.Context, c *http.Client, n *atomic.Int64) error {
	body := io.TeeReader(io.LimitReader(zeros{}, upChunk), count{n})
	req, err := http.NewRequestWithContext(ctx, "POST", speedHost+"/__up", body)
	if err != nil {
		return err
	}
	req.ContentLength = upChunk
	req.Header.Set("Referer", speedHost+"/")
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	io.Copy(io.Discard, res.Body)
	if res.StatusCode != 200 {
		return refused(res)
	}
	return nil
}

type count struct{ n *atomic.Int64 }

func (c count) Write(b []byte) (int, error) { c.n.Add(int64(len(b))); return len(b), nil }

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }
