package httpapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/realtime"
	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// StartRealtime attaches one listener before the HTTP server starts. Publishers
// run even on replicas that do not provide the optional location module.
func (s *Server) StartRealtime(ctx context.Context, pool *pgxpool.Pool, secret []byte) (func(), error) {
	if s.live.bus != nil {
		return nil, errors.New("realtime already running")
	}
	bus, err := realtime.Start(ctx, pool, secret, s.logger, s.live.apply, s.live.resync)
	if err != nil {
		return nil, err
	}
	s.live.bus = bus
	return func() {
		bus.Close()
		s.live.drain()
	}, nil
}

type watch struct {
	topic                realtime.Kind
	tenant, session      string
	check                chan struct{}
	user, family, device string
	changed              chan struct{}
}

type changes struct {
	bus     *realtime.Bus
	mu      sync.Mutex
	viewers map[*watch]struct{}
	drained chan struct{}
}

// http.Server.Shutdown does not wait for upgraded connections. Give their
// handlers time to release leases before the PostgreSQL pool closes.
func (c *changes) drain() {
	c.mu.Lock()
	if c.drained == nil {
		c.drained = make(chan struct{})
		if len(c.viewers) == 0 {
			close(c.drained)
		}
	}
	done := c.drained
	c.mu.Unlock()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

func (c *changes) subscribe(w *watch) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.viewers == nil {
		c.viewers = make(map[*watch]struct{})
	}
	if c.drained != nil || len(c.viewers) >= 2048 {
		return false
	}
	count := 0
	for current := range c.viewers {
		if current.user == w.user {
			count++
		}
	}
	if count >= realtime.MaxPerUser {
		return false
	}
	c.viewers[w] = struct{}{}
	return true
}

func (c *changes) remove(w *watch) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.viewers[w]; !ok {
		return
	}
	delete(c.viewers, w)
	if len(c.viewers) == 0 && c.drained != nil {
		close(c.drained)
	}
}

// A local change is delivered immediately. Only locally committed changes
// can be published; received messages never re-enter the publication path.
func (c *changes) publish(kind realtime.Kind, id string) {
	e := realtime.Event{Kind: kind, ID: strings.ToLower(id)}
	c.apply(e)
	if c.bus != nil {
		c.bus.Publish(e)
	}
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (c *changes) apply(e realtime.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for w := range c.viewers {
		switch e.Kind {
		case realtime.Location, realtime.Usage:
			if w.topic == e.Kind && w.device == e.ID {
				signal(w.changed)
			}
		case realtime.Device:
			if w.device == e.ID {
				signal(w.changed)
			}
		case realtime.Family:
			if w.family == e.ID {
				signal(w.changed)
			}
		case realtime.User:
			if w.user == e.ID {
				signal(w.check)
			}
		case realtime.Tenant:
			if w.tenant == e.ID {
				signal(w.check)
			}
		case realtime.Session:
			if w.session == e.ID {
				signal(w.check)
			}
		}
	}
}

func (c *changes) resync() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for w := range c.viewers {
		signal(w.changed)
	}
}

func (s *Server) watchLocation(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	if s.config.Locations == nil {
		return family.ErrNotFound
	}
	return s.watchDevice(w, r, actor, realtime.Location)
}

func (s *Server) watchUsage(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	if s.config.Reports == nil {
		return family.ErrNotFound
	}
	return s.watchDevice(w, r, actor, realtime.Usage)
}

func (s *Server) canWatch(ctx context.Context, actor family.Actor, item *watch) error {
	switch item.topic {
	case realtime.Usage:
		return s.config.Reports.CanWatch(ctx, actor, item.family, item.device)
	case realtime.Location:
		return s.config.Locations.CanWatch(ctx, actor, item.family, item.device)
	default:
		return family.ErrForbidden
	}
}

func (s *Server) watchDevice(w http.ResponseWriter, r *http.Request, actor family.Actor, channel realtime.Kind) error {
	if r.URL.RawQuery != "" || singleHeader(r, "Origin") == "" || singleHeader(r, "Origin") != s.config.AllowedOrigin {
		return family.ErrForbidden
	}
	item := &watch{
		topic: channel, user: actor.UserID, tenant: actor.TenantID, session: sessionFromContext(r.Context()).ID,
		family: strings.ToLower(chi.URLParam(r, "familyID")), device: strings.ToLower(chi.URLParam(r, "deviceID")),
		changed: make(chan struct{}, 1), check: make(chan struct{}, 1),
	}
	if !s.deviceLimiter.admit(w, r, "watch:"+actor.UserID, "Espera unos minutos antes de volver a conectar.") {
		return nil
	}
	bus := s.live.bus
	if bus == nil || !bus.Connected() {
		writeStreamUnavailable(w)
		return nil
	}
	if !s.live.subscribe(item) {
		writeStreamFull(w)
		return nil
	}
	defer s.live.remove(item)
	if err := s.canWatch(r.Context(), actor, item); err != nil {
		return err
	}
	cookie, err := r.Cookie(s.sessionCookieName())
	if err != nil {
		return family.ErrForbidden
	}
	digest := sha256.Sum256([]byte(cookie.Value))
	lease, err := bus.Acquire(r.Context(), actor.UserID)
	if errors.Is(err, realtime.ErrFull) {
		writeStreamFull(w)
		return nil
	}
	if err != nil {
		writeStreamUnavailable(w)
		return nil
	}
	defer func() {
		if lease.Release() != nil {
			s.logger.Warn("could not release websocket slot")
		}
	}()
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{s.config.AllowedOrigin}})
	// Accept writes its own handshake errors.
	if err != nil {
		return nil
	}
	defer conn.CloseNow()
	conn.SetReadLimit(256)
	ctx := conn.CloseRead(r.Context())
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		changed, heartbeat := false, false
		select {
		case <-ctx.Done():
			return nil
		case <-bus.Done():
			return nil
		case <-ticker.C:
			heartbeat = true
		case <-item.check:
		case <-item.changed:
			changed = true
		}
		probe, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = s.recheckViewer(probe, digest, actor, item)
		if err != nil {
			cancel()
			_ = conn.Close(websocket.StatusPolicyViolation, "access expired")
			return nil
		}
		if err = lease.Check(probe, heartbeat); err != nil {
			cancel()
			_ = conn.Close(websocket.StatusPolicyViolation, "connection expired")
			return nil
		}
		if changed {
			err = conn.Write(probe, websocket.MessageText, []byte("refresh"))
		} else if heartbeat {
			err = conn.Ping(probe)
		}
		cancel()
		if err != nil {
			return nil
		}
	}
}

func (s *Server) recheckViewer(ctx context.Context, digest [32]byte, actor family.Actor, item *watch) error {
	session, err := s.store.ViewerSession(ctx, item.session, digest)
	if err != nil {
		return err
	}
	if session.ID != item.session || session.User.ID != actor.UserID || session.User.PlatformRole != nil || (requiresMFA(session.User, session.Memberships) && !session.MFAVerified) {
		return family.ErrForbidden
	}
	for _, m := range session.Memberships {
		if m.TenantID == actor.TenantID && m.Role == actor.Role {
			return s.canWatch(ctx, actor, item)
		}
	}
	return errors.New("membership unavailable")
}

func writeStreamFull(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "25")
	writeError(w, 429, "rate_limited", "Hay demasiadas conexiones. Cierra otras pestañas y vuelve a intentarlo.")
}

func writeStreamUnavailable(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "15")
	writeError(w, 503, "stream_unavailable", "Los avisos en tiempo real no están disponibles. Vuelve a intentarlo en unos segundos.")
}
