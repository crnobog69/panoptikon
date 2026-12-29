// iris-tray measures in the background and shows an icon next to the clock.
package main

import (
	"context"
	_ "embed"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"fyne.io/systray"
	"golang.org/x/sys/windows"

	"panoptikon/iris/client"
)

//go:embed iris.ico
var icon []byte

//go:embed iris-game.ico
var iconGame []byte

func main() {
	os.MkdirAll(client.Dir(), 0o700)
	logTo(filepath.Join(client.Dir(), "iris.log"))
	ctx, stop := context.WithCancel(context.Background())
	client.OnQuit(stop)
	i := &client.Iris{Quit: stop}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := i.Run(ctx); err != nil && !errors.Is(err, client.ErrRunning) {
			log.Print(err)
		}
		systray.Quit()
	}()
	systray.Run(func() { menu(ctx, i, stop) }, nil)
	stop()
	select { // let the unsent slots reach the disk
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

func logTo(path string) {
	if st, err := os.Stat(path); err == nil && st.Size() > 1<<20 {
		os.Rename(path, path+".old")
	}
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		log.SetOutput(f)
	}
}

func menu(ctx context.Context, i *client.Iris, stop func()) {
	systray.SetIcon(icon)
	systray.SetTooltip("Iris")
	state := systray.AddMenuItem("Iris", "")
	state.Disable()
	open := systray.AddMenuItem("Отвори Argus", "")
	systray.AddSeparator()
	game := systray.AddMenuItem("Gamemode", "")
	auto := game.AddSubMenuItemCheckbox("Сам, кад се игра покрене", "", false)
	on := game.AddSubMenuItemCheckbox("Укључен", "", false)
	off := game.AddSubMenuItemCheckbox("Искључен", "", false)
	power := systray.AddMenuItemCheckbox("Дозволи гашење из Argus-а", "", false)
	keep := systray.AddMenuItem("Откажи гашење", "")
	keep.Hide()
	systray.AddSeparator()
	quit := systray.AddMenuItem("Изађи", "")

	set := func(mode string) {
		c := client.LoadControl()
		c.Gamemode = mode
		if err := client.SaveControl(c); err != nil {
			log.Print(err)
		}
	}
	mark := func(m *systray.MenuItem, yes bool) {
		if yes && !m.Checked() {
			m.Check()
		} else if !yes && m.Checked() {
			m.Uncheck()
		}
	}
	text, playing := "", false
	refresh := func() {
		s := i.Status()
		_, linked := client.LoadLink()
		t := "Повезан са Argus-ом"
		switch {
		case !linked:
			t = "Није повезан са Argus-ом"
		case s.Error != "":
			t = "Argus се не јавља"
		case s.Sent == 0:
			t = "Повезујем се…"
		}
		if s.Gamemode {
			t += ", Gamemode"
		}
		if t != text {
			text = t
			state.SetTitle(t)
			systray.SetTooltip("Iris: " + t)
		}
		if s.Gamemode != playing {
			if playing = s.Gamemode; playing {
				systray.SetIcon(iconGame)
			} else {
				systray.SetIcon(icon)
			}
		}
		if linked {
			open.Enable()
		} else {
			open.Disable()
		}
		m := client.LoadControl().Gamemode
		mark(power, client.LoadControl().PowerOff)
		if time.Now().Unix() < s.OffAt {
			keep.Show()
		} else {
			keep.Hide()
		}
		mark(auto, m == "auto")
		mark(on, m == "on")
		mark(off, m == "off")
	}
	refresh()
	go func() {
		t := time.NewTicker(3 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-open.ClickedCh:
				if l, ok := client.LoadLink(); ok {
					browse("http://" + l.Server + "/")
				}
			case <-auto.ClickedCh:
				set("auto")
			case <-on.ClickedCh:
				set("on")
			case <-off.ClickedCh:
				set("off")
			case <-power.ClickedCh:
				c := client.LoadControl()
				c.PowerOff = !c.PowerOff
				if err := client.SaveControl(c); err != nil {
					log.Print(err)
				}
			case <-keep.ClickedCh:
				if err := client.KeepOn(); err != nil {
					log.Print(err)
				}
			case <-quit.ClickedCh:
				stop()
				return
			}
			refresh()
		}
	}()
}

func browse(url string) {
	verb, _ := windows.UTF16PtrFromString("open")
	u, _ := windows.UTF16PtrFromString(url)
	windows.ShellExecute(0, verb, u, nil, nil, windows.SW_SHOWNORMAL)
}
