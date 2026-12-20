//go:build !windows

package mpv

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"testing"
	"time"
)

func TestUnixSocketIPC(t *testing.T) {
	addr, cleanup := ipcAddress("test", 1)
	defer cleanup()
	if len(addr) >= 104 {
		t.Fatalf("socket path too long for sockaddr_un: %d (%q)", len(addr), addr)
	}

	ln, err := net.Listen("unix", addr)
	if err != nil {
		t.Fatalf("listen unix %q: %v", addr, err)
	}
	defer ln.Close()

	// Serve two connections (command and event), matching mpv's IPC server.
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					var req struct {
						Command   []any  `json:"command"`
						RequestID *int64 `json:"request_id"`
					}
					if json.Unmarshal(sc.Bytes(), &req) != nil || len(req.Command) == 0 {
						continue
					}
					cmd, _ := req.Command[0].(string)
					switch cmd {
					case "observe_property":
						ev, _ := json.Marshal(map[string]any{
							"event": "property-change",
							"name":  req.Command[2],
							"id":    req.Command[1],
							"data":  true,
						})
						_, _ = c.Write(append(ev, '\n'))
					case "get_property":
						resp, _ := json.Marshal(map[string]any{
							"request_id": req.RequestID,
							"error":      "success",
							"data":       "ok",
						})
						_, _ = c.Write(append(resp, '\n'))
					default:
						resp, _ := json.Marshal(map[string]any{
							"request_id": req.RequestID,
							"error":      "success",
						})
						_, _ = c.Write(append(resp, '\n'))
					}
				}
			}(conn)
		}
	}()

	cf, err := dialIPC(addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dialIPC cmd: %v", err)
	}
	cc := newCmdConn(cf)
	defer cc.close()

	raw, err := cc.call(time.Second, "get_property", "pause")
	if err != nil || string(raw) != `"ok"` {
		t.Fatalf("cmd call: raw=%s err=%v", raw, err)
	}

	ef, err := dialIPC(addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dialIPC event: %v", err)
	}
	ec, err := newEventConn(ef, []string{"pause"})
	if err != nil {
		t.Fatalf("newEventConn: %v", err)
	}
	defer ec.close()

	got := make(chan ipcLine, 1)
	go ec.loop(func(line ipcLine) {
		select {
		case got <- line:
		default:
		}
	})
	select {
	case ev := <-got:
		if ev.Event != "property-change" || ev.Name != "pause" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for event")
	}

	_ = ln.Close()
	cleanup()
	if _, err := os.Stat(addr); !os.IsNotExist(err) {
		t.Fatalf("cleanup did not remove socket %q: err=%v", addr, err)
	}
}
