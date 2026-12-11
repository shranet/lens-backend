package agent

// ssh -L Unix socket tunnel (server bo'yicha bitta, qayta ishlatiladi) — ruvex-lens deployagent/tunnel.go dan.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
)

const (
	tunnelWait     = 10 * time.Second
	tunnelIdle     = 60 * time.Second
	tunnelPollStep = 100 * time.Millisecond
	tunnelSocket   = "pg.sock"
	remotePGAddr   = "127.0.0.1:5432"
)

var errStopping = errors.New("agent tóxtamoqda")

// tunnel — ssh -L <0700 papka>/pg.sock → serverdagi 127.0.0.1:5432. TCP port emas: PC dagi boshqa user (claude)
// tunnel orqali prod bazaga ulana olmaydi va portni oldindan egallab, soxta server bilan parolni ololmaydi.
type tunnel struct {
	dir, sock string
	cancel    context.CancelFunc
	exited    chan struct{}
	// waitErr — ssh qanday chiqdi (exited yopilgandan keyin o'qiladi).
	waitErr error
	users   int
	idle    *time.Timer
}

func (t *tunnel) alive() bool {
	select {
	case <-t.exited:
		return false
	default:
		return true
	}
}

// close — ssh jarayon guruhi o'ldiriladi, papka (socket bilan) o'chiriladi.
func (t *tunnel) close() {
	t.cancel()
	<-t.exited
	_ = os.RemoveAll(t.dir)
}

// tunnelPool — server bo'yicha bitta tunnel; tunnelIdle davomida ishlatilmasa yopiladi (har so'rovga yangi ssh
// handshake bo'lmasin). Tunnel qulfdan tashqarida ochiladi (opening): sekin server boshqa serverlarni kutdirmaydi.
type tunnelPool struct {
	mu      sync.Mutex
	m       map[string]*tunnel
	opening map[string]chan struct{}
	closed  bool
}

func (p *tunnelPool) acquire(ctx context.Context, a *Agent, srv target) (*tunnel, func(), error) {
	server := srv.addr()
	for {
		t, wait, err := p.take(server)
		if err != nil || t != nil {
			return t, p.releaser(server, t), err
		}
		if wait != nil {
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, nil, pgError(ctx.Err())
			}
		}
		return p.open(ctx, a, srv)
	}
}

// take — tirik tunnel (users++) yoki boshqasi ochayotgan bo'lsa — kutish kanali; ikkalasi ham nil — ochish navbati
// shu chaqiruvchiniki (opening ga yozilgan).
func (p *tunnelPool) take(server string) (*tunnel, chan struct{}, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, nil, errStopping
	}
	if t := p.m[server]; t != nil {
		if t.alive() {
			if t.idle != nil {
				t.idle.Stop()
				t.idle = nil
			}
			t.users++
			return t, nil, nil
		}
		delete(p.m, server)
		t.close()
	}
	if ch, ok := p.opening[server]; ok {
		return nil, ch, nil
	}
	if p.opening == nil {
		p.opening = map[string]chan struct{}{}
	}
	p.opening[server] = make(chan struct{})
	return nil, nil, nil
}

func (p *tunnelPool) open(ctx context.Context, a *Agent, srv target) (*tunnel, func(), error) {
	server := srv.addr()
	t, err := a.openTunnel(ctx, srv)
	p.mu.Lock()
	defer p.mu.Unlock()
	close(p.opening[server])
	delete(p.opening, server)
	if err != nil {
		return nil, nil, err
	}
	if p.closed {
		t.close()
		return nil, nil, errStopping
	}
	if p.m == nil {
		p.m = map[string]*tunnel{}
	}
	p.m[server] = t
	t.users++
	return t, p.releaser(server, t), nil
}

func (p *tunnelPool) releaser(server string, t *tunnel) func() {
	if t == nil {
		return nil
	}
	var once sync.Once
	return func() { once.Do(func() { p.release(server, t) }) }
}

func (p *tunnelPool) release(server string, t *tunnel) {
	p.mu.Lock()
	defer p.mu.Unlock()
	t.users--
	if t.users > 0 || p.m[server] != t {
		return
	}
	if !t.alive() {
		delete(p.m, server)
		t.close()
		return
	}
	t.idle = time.AfterFunc(tunnelIdle, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		// Taymer to'xtatilguncha ishga tushgan bo'lishi mumkin — tunnel yana ishlatilayotgan bo'lsa yopilmaydi.
		if p.m[server] == t && t.users == 0 {
			delete(p.m, server)
			t.close()
		}
	})
}

// closeAll — agent to'xtaganda: hamma ssh jarayonlari o'ldiriladi (yetim tunnel qolmasin).
func (p *tunnelPool) closeAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	for server, t := range p.m {
		if t.idle != nil {
			t.idle.Stop()
		}
		t.close()
		delete(p.m, server)
	}
}

// openTunnel — shranet ning SSH kaliti; faqat yónaltiriş (buyruq, agent, X11 yóq), host kaliti slens bazasida
// tasdiqlangan bólişi şart (known_hosts — tunnel papkasida). Socket faqat agent kira oladigan papkada (MkdirTemp —
// 0700) va 0600 huquq bilan.
func (a *Agent) openTunnel(ctx context.Context, srv target) (*tunnel, error) {
	server := srv.addr()
	dir, err := os.MkdirTemp("", "slens-db-")
	if err != nil {
		return nil, fmt.Errorf("tunnel papkasi: %w", err)
	}
	kh, err := writeKnownHosts(dir, srv)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	sock := filepath.Join(dir, tunnelSocket)
	tctx, cancel := context.WithCancel(context.Background())
	argv := append(sshBase(srv.port, kh), "-N", "-o", "ExitOnForwardFailure=yes",
		"-o", "StreamLocalBindMask=0177", "-o", "StreamLocalBindUnlink=yes",
		"-L", sock+":"+remotePGAddr, "root@"+srv.ip)
	cmd := exec.CommandContext(tctx, "ssh", argv...)
	setGroup(cmd)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("ssh: %w", err)
	}
	t := &tunnel{dir: dir, sock: sock, cancel: cancel, exited: make(chan struct{})}
	go func() { t.waitErr = cmd.Wait(); close(t.exited) }()
	deadline := time.Now().Add(tunnelWait)
	for {
		if info, err := os.Stat(sock); err == nil && info.Mode()&fs.ModeSocket != 0 {
			return t, nil
		}
		select {
		case <-t.exited:
			a.log.Warn("ssh tunnel", "server", server, "stderr", tail(stderr.String(), 500))
			t.close()
			return nil, failure(agentapi.CodeServerUnreachable, msgUnreachable)
		case <-ctx.Done():
			t.close()
			return nil, pgError(ctx.Err())
		case <-time.After(tunnelPollStep):
		}
		if time.Now().After(deadline) {
			t.close()
			a.log.Warn("ssh tunnel vaqti tugadi", "server", server)
			return nil, failure(agentapi.CodeServerUnreachable, msgUnreachable)
		}
	}
}
