package main

import (
	"embed"
	"encoding/base64"
	"encoding/binary"
	"log"
	"net"
	"os"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/crypto/ssh"
)

//go:embed all:frontend/dist
var assets embed.FS

const (
	high = 256 << 10 // pause reading from SSH when unacked > high
	low  = 64 << 10  // resume when unacked < low
)

// frame types JS->Go: 0 input, 1 ack(u32), 2 resize(u16 cols,u16 rows), 9 metrics(json text)
type transport struct {
	send    func([]byte) error
	receive func() ([]byte, error)
}

func handleTerm(c *application.StreamConn) { runTerm(transport{c.Send, c.Receive}) }

func runTerm(c transport) {
	keyPath := os.Getenv("S3_KEY")
	addr := os.Getenv("S3_ADDR")
	if addr == "" {
		addr = "127.0.0.1:2201"
	}
	kb, err := os.ReadFile(keyPath)
	if err != nil {
		c.send([]byte("key read error: " + err.Error() + "\r\n"))
		return
	}
	signer, _ := ssh.ParsePrivateKey(kb)
	cl, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "tester", Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: func(string, net.Addr, ssh.PublicKey) error { return nil }, Timeout: 5 * time.Second}) // spike only
	if err != nil {
		c.send([]byte("dial error: " + err.Error() + "\r\n"))
		return
	}
	defer cl.Close()
	sess, _ := cl.NewSession()
	sess.RequestPty("xterm-256color", 24, 80, ssh.TerminalModes{ssh.ECHO: 1})
	in, _ := sess.StdinPipe()
	out, _ := sess.StdoutPipe()
	sess.Shell()

	var mu sync.Mutex
	cond := sync.NewCond(&mu)
	unacked := 0
	go func() {
		buf := make([]byte, 32<<10)
		for {
			mu.Lock()
			for unacked > high {
				cond.Wait()
			}
			mu.Unlock()
			n, err := out.Read(buf)
			if n > 0 {
				mu.Lock()
				unacked += n
				mu.Unlock()
				if c.send(append([]byte(nil), buf[:n]...)) != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		m, err := c.receive()
		if err != nil {
			return
		}
		if len(m) == 0 {
			continue
		}
		switch m[0] {
		case 0:
			in.Write(m[1:])
		case 1:
			if len(m) >= 5 {
				mu.Lock()
				unacked -= int(binary.BigEndian.Uint32(m[1:5]))
				if unacked < low {
					cond.Broadcast()
				}
				mu.Unlock()
			}
		case 2:
			if len(m) >= 5 {
				sess.WindowChange(int(binary.BigEndian.Uint16(m[3:5])), int(binary.BigEndian.Uint16(m[1:3])))
			}
		case 9:
			log.Printf("METRICS %s", m[1:])
		}
	}
}

func main() {
	app := application.New(application.Options{
		Name:   "s3term",
		Assets: application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Mac:    application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	app.HandleStream("term", handleTerm)
	in := make(chan []byte, 1024)
	started := false
	app.Event.On("term-in", func(e *application.CustomEvent) {
		b, _ := base64.StdEncoding.DecodeString(e.Data.(string))
		if len(b) > 0 && b[0] == 100 && !started { // 'open' frame
			started = true
			go runTerm(transport{
				send:    func(d []byte) error { app.Event.Emit("term-out", base64.StdEncoding.EncodeToString(d)); return nil },
				receive: func() ([]byte, error) { return <-in, nil },
			})
			return
		}
		in <- b
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "S3 terminal spike", Width: 1000, Height: 640,
		BackgroundColour: application.NewRGB(14, 15, 20), URL: "/" + os.Getenv("S3_HASH"),
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
