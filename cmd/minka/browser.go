package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"

	"github.com/obahamondev/Minka/internal/domain"
)

// The caller supplies the bound listener address. Never forward arbitrary origins,
// paths, query parameters, credentials or the operator's full environment.
func localBrowserCommand(system, origin string) (*exec.Cmd, error) {
	const prefix = "https://127.0.0.1:"
	if len(origin) <= len(prefix) || origin[:len(prefix)] != prefix {
		return nil, domain.ErrDenied
	}
	port, err := strconv.ParseUint(origin[len(prefix):], 10, 16)
	if err != nil || port == 0 || prefix+strconv.FormatUint(port, 10) != origin {
		return nil, domain.ErrDenied
	}
	var bin string
	switch system {
	case "linux":
		bin = "/usr/bin/xdg-open"
	case "darwin":
		bin = "/usr/bin/open"
	default:
		return nil, errors.New("no supported browser launcher")
	}
	cmd := exec.Command(bin, origin)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	for _, key := range []string{"HOME", "LANG", "DISPLAY", "WAYLAND_DISPLAY", "XDG_RUNTIME_DIR", "XAUTHORITY", "DBUS_SESSION_BUS_ADDRESS"} {
		if v, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	return cmd, nil
}

func openLocalBrowser(addr net.Addr) {
	cmd, err := localBrowserCommand(runtime.GOOS, "https://"+addr.String())
	if err != nil || cmd.Run() != nil {
		fmt.Fprintln(os.Stderr, "Browser launcher unavailable. Open the printed loopback address manually.")
	}
}
