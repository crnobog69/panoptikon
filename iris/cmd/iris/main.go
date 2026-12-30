// iris is the terminal side of Iris: connecting to Argus, Gamemode, status and updates. On
// Linux it also does the measuring ("iris run").
package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"panoptikon/iris/client"
	"panoptikon/shared/update"
	"panoptikon/shared/wire"
)

var commands = [][2]string{
	{"connect <код>", "повежи са Argus-ом (код је на страни Додај уређај)"},
	{"status", "шта Iris сада ради"},
	{"gamemode auto|on|off", "сам кад се игра покрене, укључен, искључен"},
	{"power on|off|cancel", "сме ли Argus да угаси рачунар, откажи гашење"},
	{"boot on|off", "ради и пре него што се неко пријави"},
	{"update", "ажурирај одмах"},
	{"run", "мери у овом прозору (на Linux-у то ради systemd)"},
	{"version", "која је верзија"},
}

func help() {
	out.logo(client.Version)
	out.line("Iris мери интернет на овом рачунару и шаље податке Argus-у.")
	out.line("")
	for i, c := range commands {
		out.line(out.paint(gray, "iris ") + out.paint(rainbow[i*2%len(rainbow)], fmt.Sprintf("%-23s", c[0])) + c[1])
	}
	if out.live {
		out.line("")
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	args := append(os.Args[1:], "", "")
	var err error
	switch args[0] {
	case "connect":
		err = connect(ctx, args[1])
	case "status":
		status()
	case "gamemode":
		err = gamemode(args[1])
	case "power":
		err = power(args[1])
	case "boot":
		err = boot(args[1])
	case "update":
		err = updateNow(ctx)
	case "run":
		err = run(ctx, stop)
	case "version":
		fmt.Println(client.Version)
	case "", "help", "-h", "--help":
		help()
	default:
		help()
		os.Exit(2)
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			err = errors.New("Прекинуто.")
		}
		bad.line(bad.state(red, err.Error()))
		os.Exit(1)
	}
}

func run(ctx context.Context, stop func()) error {
	s, _ := client.LoadStatus()
	if l, ok := client.LoadLink(); out.live && ok && !s.Fresh() {
		out.logo(client.Version)
		out.line(out.state(green, "Мерим и шаљем на "+l.Server+". Ctrl+C прекида."))
	}
	i := &client.Iris{Quit: stop}
	return i.Run(ctx)
}

func connect(ctx context.Context, code string) error {
	if code == "" {
		return errors.New("недостаје код, на пример: iris connect 20261220-2244-100.101.102.103")
	}
	w := out.wait("Јављам се Argus-у…")
	name, err := client.Connect(ctx, code, func(server string) { w.say("Потврди овај уређај на http://" + server + "/dodaj") })
	w.stop()
	if err != nil {
		return err
	}
	out.line(out.state(green, "Повезано. Овај уређај је у Argus-у: "+out.bold(name)))
	if s, ok := client.LoadStatus(); !ok || !s.Fresh() {
		start()
	}
	return nil
}

var modes = map[string]string{"auto": "сам, кад се игра покрене", "on": "укључен", "off": "искључен"}

func gamemode(m string) error {
	c := client.LoadControl()
	switch {
	case m == "":
		m = c.Gamemode
		defer out.line("Промени са: iris gamemode auto, on или off")
	case modes[m] == "":
		return errors.New("може само: iris gamemode auto, on или off")
	default:
		c.Gamemode = m
		if err := client.SaveControl(c); err != nil {
			return err
		}
	}
	out.line(out.state(map[string]int{"auto": amber, "on": green, "off": gray}[m], "Gamemode: "+out.bold(modes[m])))
	return nil
}

func power(m string) error {
	c := client.LoadControl()
	switch m {
	case "":
		defer out.line("Промени са: iris power on или off")
	case "on", "off":
		c.PowerOff = m == "on"
		if err := client.SaveControl(c); err != nil {
			return err
		}
	case "cancel":
		if err := client.KeepOn(); err != nil {
			return err
		}
		out.line(out.state(green, "Гашење је отказано."))
		return nil
	default:
		return errors.New("може само: iris power on, off или cancel")
	}
	t, col := "није дозвољено", gray
	if c.PowerOff {
		t, col = "дозвољено", green
	}
	out.line(out.state(col, "Гашење из Argus-а: "+out.bold(t)))
	return nil
}

func boot(m string) error {
	switch m {
	case "":
		defer out.line("Промени са: iris boot on или off")
	case "on", "off":
		if err := client.SetBoot(m == "on"); err != nil {
			return err
		}
		if m == "on" {
			defer out.line("У Tailscale-у мора да буде укључено да ради и кад нико није пријављен (Run unattended).")
		}
	default:
		return errors.New("може само: iris boot on или off")
	}
	t, col := "не", gray
	if client.BootSet() {
		t, col = "да", green
	}
	out.line(out.state(col, "Ради пре пријаве: "+out.bold(t)))
	return nil
}

// ago says how long it has been, as long as that is easier to read than the time itself.
func ago(t time.Time) string {
	switch d := time.Since(t); {
	case d < time.Minute:
		return fmt.Sprintf("пре %d с", max(int(d.Seconds()), 0))
	case d < time.Hour:
		return fmt.Sprintf("пре %d мин", int(d.Minutes()))
	}
	return t.Format("02.01.2006. 15:04:05")
}

func status() {
	l, linked := client.LoadLink()
	s, _ := client.LoadStatus()
	out.logo(client.Version)
	if !out.live {
		out.row("Верзија", client.Version)
	}
	switch {
	case !linked:
		out.row("Argus", out.state(gray, "није повезан, покрени iris connect <код>"))
	case !s.Fresh():
		out.row("Argus", l.Server)
		out.row("Мерење", out.state(red, "Iris не ради"))
	case s.Error != "":
		out.row("Argus", out.state(red, l.Server+", "+s.Error))
	default:
		out.row("Argus", out.state(green, l.Server+", повезан"))
	}
	if linked && s.Fresh() {
		if s.Orders.Name != "" {
			out.row("Уређај", s.Orders.Name)
		}
		if s.Sent > 0 {
			out.row("Последње слање", ago(time.Unix(s.Sent, 0)))
		}
		if s.Waiting > 6 {
			out.row("Чека слање", out.paint(amber, fmt.Sprintf("%d мин мерења", s.Waiting/6)))
		}
		if update.Newer(s.Orders.Version, client.Version) {
			out.row("Нова верзија", out.paint(amber, s.Orders.Version)+", покрени iris update")
		}
		on, c := "искључен", gray
		if s.Gamemode {
			on, c = "укључен", green
		}
		if m := client.LoadControl().Gamemode; m == "auto" {
			on += " (сам се укључује: " + strings.Join(s.Orders.Programs, ", ") + ")"
		}
		out.row("Gamemode", out.state(c, on))
		if t := time.Unix(s.OffAt, 0); s.OffAt > 0 && time.Now().Before(t) {
			out.row("Гашење", out.state(red, "у "+t.Format("15:04:05")+", откажи са iris power cancel"))
		} else if client.LoadControl().PowerOff {
			out.row("Гашење", "дозвољено из Argus-а")
		}
		pings(s)
	}
	if out.live {
		out.line("")
	}
}

// pings shows the last ten seconds, target by target.
func pings(s client.Status) {
	names := map[string]string{wire.KeyRouter: "Рутер", wire.KeyISP: "Провајдер"}
	for _, t := range s.Orders.Targets {
		names[t.Key] = t.Name
	}
	for i, r := range s.Rows {
		if i == 0 {
			out.line("")
		}
		n := names[r.Key]
		if n == "" {
			n = r.Key
		}
		ping := "–"
		if r.Lost < r.Sent {
			ping = number(r.Avg) + " ms"
		}
		loss, c := "без губитка", green
		if r.Lost > 0 {
			loss, c = fmt.Sprintf("изгубљено %d од %d", r.Lost, r.Sent), red
		}
		out.row(n, out.bold(fmt.Sprintf("%-10s", ping))+out.state(c, loss))
	}
}

// number writes small values with one decimal, as the web page does.
func number(f float64) string {
	if f >= 10 {
		return fmt.Sprint(math.Round(f))
	}
	return strings.Replace(fmt.Sprintf("%.1f", f), ".", ",", 1)
}

func updateNow(ctx context.Context) error {
	if _, ok := client.LoadLink(); !ok {
		return errors.New("Iris није повезан са Argus-ом, а нова верзија стиже од њега")
	}
	s, _ := client.LoadStatus()
	switch {
	case !s.Fresh():
		return errors.New("Iris не ради, па не може да се ажурира")
	case s.Error != "":
		return errors.New(s.Error)
	case !update.Newer(s.Orders.Version, client.Version):
		out.line(out.state(green, "Већ је најновија верзија, "+out.bold(client.Version)))
		return nil
	case s.Gamemode:
		out.line(out.state(amber, "Gamemode је укључен. Ажурирам чим се искључи."))
	}
	c := client.LoadControl()
	c.Update = true
	if err := client.SaveControl(c); err != nil || s.Gamemode {
		return err
	}
	w := out.wait("Ажурирам на " + s.Orders.Version + "…")
	err := updated(ctx, s)
	w.stop()
	if err == nil {
		out.line(out.state(green, "Готово, сада је "+out.bold(s.Orders.Version)))
	}
	return err
}

// updated waits until the new Iris speaks up.
func updated(ctx context.Context, s client.Status) error {
	for range 90 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
		n, _ := client.LoadStatus()
		if n.Fresh() && n.Version == s.Orders.Version {
			return nil
		}
		if n.Error != "" && n.Time > s.Time {
			return errors.New(n.Error)
		}
	}
	return errors.New("траје дуже него обично, провери са: iris status")
}
