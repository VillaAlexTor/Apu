package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
)

// This single-instance hub carries invalidations only. A slow viewer consumes
// one slot regardless of how many events arrived while the tab was busy.
type topic uint8

const (
	allTopics topic = iota
	locationTopic
	usageTopic
)

type watch struct {
	topic                topic
	user, family, device string
	changed              chan struct{}
}

type changes struct {
	mu      sync.Mutex
	viewers map[*watch]struct{}
}

func (c *changes) subscribe(w *watch) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.viewers == nil {
		c.viewers = make(map[*watch]struct{})
	}
	if len(c.viewers) >= 2048 {
		return false
	}
	count := 0
	for current := range c.viewers {
		if current.user == w.user {
			count++
		}
	}
	if count >= 6 {
		return false
	}
	c.viewers[w] = struct{}{}
	return true
}

func (c *changes) remove(w *watch) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.viewers, w)
}

func (c *changes) notify(deviceID, familyID string) {
	c.invalidate(allTopics, deviceID, familyID)
}

func (c *changes) invalidate(event topic, deviceID, familyID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for w := range c.viewers {
		if (event == allTopics || w.topic == event) && (w.device == deviceID || w.family == familyID) {
			select {
			case w.changed <- struct{}{}:
			default:
			}
		}
	}
}

func (s *Server) watchLocation(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	if s.config.Locations == nil {
		return family.ErrNotFound
	}
	return s.watchDevice(w, r, actor, locationTopic)
}

func (s *Server) watchUsage(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	if s.config.Reports == nil {
		return family.ErrNotFound
	}
	return s.watchDevice(w, r, actor, usageTopic)
}

func (s *Server) canWatch(ctx context.Context, actor family.Actor, item *watch) error {
	switch item.topic {
	case usageTopic:
		return s.config.Reports.CanWatch(ctx, actor, item.family, item.device)
	case locationTopic:
		return s.config.Locations.CanWatch(ctx, actor, item.family, item.device)
	default:
		return family.ErrForbidden
	}
}

func (s *Server) watchDevice(w http.ResponseWriter, r *http.Request, actor family.Actor, channel topic) error {
	if r.URL.RawQuery != "" || singleHeader(r, "Origin") == "" || singleHeader(r, "Origin") != s.config.AllowedOrigin {
		return family.ErrForbidden
	}
	item := &watch{topic: channel, user: actor.UserID, family: strings.ToLower(chi.URLParam(r, "familyID")), device: strings.ToLower(chi.URLParam(r, "deviceID")), changed: make(chan struct{}, 1)}
	if !s.deviceLimiter.admit(w, r, "watch:"+actor.UserID, "Espera unos minutos antes de volver a conectar.") {
		return nil
	}
	if !s.live.subscribe(item) {
		writeError(w, 429, "rate_limited", "Hay demasiadas conexiones. Cierra otras pestañas y vuelve a intentarlo.")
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
		changed := false
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		case <-item.changed:
			changed = true
		}
		probe, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = s.recheckViewer(probe, cookie.Value, actor, item)
		if err != nil {
			cancel()
			_ = conn.Close(websocket.StatusPolicyViolation, "access expired")
			return nil
		}
		if changed {
			err = conn.Write(probe, websocket.MessageText, []byte("refresh"))
		} else {
			err = conn.Ping(probe)
		}
		cancel()
		if err != nil {
			return nil
		}
	}
}

func (s *Server) recheckViewer(ctx context.Context, token string, actor family.Actor, item *watch) error {
	session, err := s.store.SessionByToken(ctx, token)
	if err != nil {
		return err
	}
	if session.User.ID != actor.UserID || session.User.PlatformRole != nil || (requiresMFA(session.User, session.Memberships) && !session.MFAVerified) {
		return family.ErrForbidden
	}
	for _, m := range session.Memberships {
		if m.TenantID == actor.TenantID && m.Role == actor.Role {
			return s.canWatch(ctx, actor, item)
		}
	}
	return errors.New("membership unavailable")
}
