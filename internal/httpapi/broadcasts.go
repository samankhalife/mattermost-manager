package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/samankhalife/mattermost-manager/internal/broadcast"
	"github.com/samankhalife/mattermost-manager/internal/queue"
)

func (h handler) broadcastService() *broadcast.Service {
	if h.d.Broadcasts != nil {
		return h.d.Broadcasts
	}
	if h.d.DB == nil {
		return nil
	}
	return &broadcast.Service{DB: h.d.DB, Queue: queue.New(h.d.DB)}
}
func (h handler) broadcastID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}
func (h handler) broadcastDeliveries(w http.ResponseWriter, r *http.Request) {
	s := h.broadcastService()
	if s == nil {
		serverErr(w, errors.New("broadcast service unavailable"))
		return
	}
	id, e := h.broadcastID(r)
	if e != nil {
		validation(w, map[string][]string{"id": {"invalid broadcast ID"}})
		return
	}
	d, e := s.Deliveries(r.Context(), id)
	if e != nil {
		serverErr(w, e)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": d})
}
func (h handler) broadcastEnqueue(w http.ResponseWriter, r *http.Request) {
	h.broadcastOp(w, r, func(s *broadcast.Service, c context.Context, id int64) (int, error) { return s.Enqueue(c, id) })
}
func (h handler) broadcastReplay(w http.ResponseWriter, r *http.Request) {
	h.broadcastOp(w, r, func(s *broadcast.Service, c context.Context, id int64) (int, error) { return s.Replay(c, id) })
}
func (h handler) broadcastRetry(w http.ResponseWriter, r *http.Request) {
	h.broadcastOp(w, r, func(s *broadcast.Service, c context.Context, id int64) (int, error) { return s.RetryFailed(c, id) })
}
func (h handler) broadcastOp(w http.ResponseWriter, r *http.Request, fn func(*broadcast.Service, context.Context, int64) (int, error)) {
	if h.writesForbidden(w) {
		return
	}
	s := h.broadcastService()
	if s == nil {
		serverErr(w, errors.New("broadcast service unavailable"))
		return
	}
	id, e := h.broadcastID(r)
	if e != nil {
		validation(w, map[string][]string{"id": {"invalid broadcast ID"}})
		return
	}
	n, e := fn(s, r.Context(), id)
	if e != nil {
		serverErr(w, e)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"success": true, "queued": n})
}
