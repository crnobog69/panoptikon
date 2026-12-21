// iris is the terminal side of Iris: connecting to Argus, Gamemode, status and updates. On
// Linux it also does the measuring ("iris run").
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"panoptikon/iris/client"
	"panoptikon/shared/update"
)

const help = `Iris мери интернет на овом рачунару и шаље податке Argus-у.

  iris connect <код>            повежи са Argus-ом (код је на страни Додај уређај)
  iris status                   шта Iris сада ради
  iris gamemode auto|on|off     сам кад се игра покрене, укључен, искључен
  iris update                   ажурирај одмах
  iris run                      мери у овом прозору (на Linux-у то ради systemd)
  iris version`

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
	case "update":
		err = updateNow(ctx)
	case "run":
		i := &client.Iris{Quit: stop}
		err = i.Run(ctx)
	case "version":
		fmt.Println(client.Version)
	case "", "help", "-h", "--help":
		fmt.Println(help)
	default:
		fmt.Println(help)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func connect(ctx context.Context, code string) error {
	if code == "" {
		return fmt.Errorf("недостаје код, на пример: iris connect 20261220-2244-100.101.102.103")
	}
	name, err := client.Connect(ctx, code, func(s string) { fmt.Println(s) })
	if err != nil {
		return err
	}
	fmt.Printf("Повезано. Овај уређај је у Argus-у: %s\n", name)
	if s, ok := client.LoadStatus(); !ok || !s.Fresh() {
		start()
	}
	return nil
}

var modes = map[string]string{"auto": "сам, кад се игра покрене", "on": "укључен", "off": "искључен"}

func gamemode(m string) error {
	if modes[m] == "" {
		return fmt.Errorf("iris gamemode auto, on или off (сада: %s)", modes[client.LoadControl().Gamemode])
	}
	c := client.LoadControl()
	c.Gamemode = m
	if err := client.SaveControl(c); err != nil {
		return err
	}
	fmt.Println("Gamemode: " + modes[m])
	return nil
}

func status() {
	l, linked := client.LoadLink()
	s, _ := client.LoadStatus()
	row := func(k, v string) { fmt.Printf("%-18s%s\n", k, v) }
	row("Верзија", client.Version)
	switch {
	case !linked:
		row("Argus", "није повезан, покрени iris connect <код>")
	case !s.Fresh():
		row("Argus", l.Server)
		row("Мерење", "Iris не ради")
		return
	case s.Error != "":
		row("Argus", l.Server+", "+s.Error)
	default:
		row("Argus", l.Server+", повезан")
	}
	if s.Sent > 0 {
		row("Последње слање", time.Unix(s.Sent, 0).Format("02.01.2006. 15:04:05"))
	}
	if s.Waiting > 6 {
		row("Чека слање", fmt.Sprintf("%d мин мерења", s.Waiting/6))
	}
	on := "искључен"
	if s.Gamemode {
		on = "укључен"
	}
	if m := client.LoadControl().Gamemode; m == "auto" {
		on += " (сам се укључује: " + strings.Join(s.Orders.Programs, ", ") + ")"
	}
	row("Gamemode", on)
}

func updateNow(ctx context.Context) error {
	if _, ok := client.LoadLink(); !ok {
		return fmt.Errorf("Iris није повезан са Argus-ом, а нова верзија стиже од њега")
	}
	s, _ := client.LoadStatus()
	switch {
	case !s.Fresh():
		return fmt.Errorf("Iris не ради, па не може да се ажурира")
	case s.Error != "":
		return fmt.Errorf("%s", s.Error)
	case !update.Newer(s.Orders.Version, client.Version):
		fmt.Println("Већ је најновија верзија, " + client.Version)
		return nil
	case s.Gamemode:
		fmt.Println("Gamemode је укључен. Ажурирам чим се искључи.")
	}
	c := client.LoadControl()
	c.Update = true
	if err := client.SaveControl(c); err != nil || s.Gamemode {
		return err
	}
	fmt.Println("Ажурирам на " + s.Orders.Version + "…")
	for range 90 {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
		n, _ := client.LoadStatus()
		if n.Fresh() && n.Version == s.Orders.Version {
			fmt.Println("Готово.")
			return nil
		}
		if n.Error != "" && n.Time > s.Time {
			return fmt.Errorf("%s", n.Error)
		}
	}
	return fmt.Errorf("траје дуже него обично, провери са: iris status")
}
