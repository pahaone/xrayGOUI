package server

import (
	"net/http"

	"xraygoui/internal/subscription"
)

// subscriptionView is the API representation of a subscription: the stored
// record plus the number of profiles created from it.
type subscriptionView struct {
	*subscription.Subscription
	Profiles int `json:"profiles"`
}

func (s *Server) subscriptionView(sub *subscription.Subscription) subscriptionView {
	return subscriptionView{Subscription: sub, Profiles: s.subs.CountProfiles(sub.ID)}
}

// handleListSubscriptions lists the subscriptions.
func (s *Server) handleListSubscriptions(w http.ResponseWriter, _ *http.Request) {
	list, err := s.subs.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	views := make([]subscriptionView, 0, len(list))
	for _, sub := range list {
		views = append(views, s.subscriptionView(sub))
	}
	writeJSON(w, http.StatusOK, views)
}

// handleCreateSubscription adds a subscription and runs its first
// synchronization. Fetch/parse errors are reported via lastUpdate, not HTTP.
func (s *Server) handleCreateSubscription(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL           string `json:"url"`
		Name          string `json:"name"`
		UserAgent     string `json:"userAgent"`
		IntervalHours int    `json:"intervalHours"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sub, err := s.subs.Add(subscription.AddInput{
		URL:           body.URL,
		Name:          body.Name,
		UserAgent:     body.UserAgent,
		IntervalHours: body.IntervalHours,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, s.subscriptionView(sub))
}

// handleUpdateSubscription applies a partial update; an enabled subscription
// is re-synchronized immediately.
func (s *Server) handleUpdateSubscription(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL           *string `json:"url"`
		Name          *string `json:"name"`
		UserAgent     *string `json:"userAgent"`
		IntervalHours *int    `json:"intervalHours"`
		Enabled       *bool   `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sub := s.subs.Update(r.PathValue("id"), subscription.UpdatePatch{
		URL:           body.URL,
		Name:          body.Name,
		UserAgent:     body.UserAgent,
		IntervalHours: body.IntervalHours,
		Enabled:       body.Enabled,
	})
	if sub == nil {
		writeError(w, http.StatusNotFound, "err.subNotFound")
		return
	}
	writeJSON(w, http.StatusOK, s.subscriptionView(sub))
}

// handleDeleteSubscription removes a subscription; the query parameter
// deleteProfiles=1 also removes the profiles created from it.
func (s *Server) handleDeleteSubscription(w http.ResponseWriter, r *http.Request) {
	deleteProfiles := r.URL.Query().Get("deleteProfiles") == "1"
	if err := s.subs.Delete(r.PathValue("id"), deleteProfiles); err != nil {
		writeError(w, http.StatusNotFound, "err.subNotFound")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleSyncSubscription forces an immediate synchronization. The response
// carries the subscription with the fresh lastUpdate (fetch errors are
// reported there, so the UI can display them).
func (s *Server) handleSyncSubscription(w http.ResponseWriter, r *http.Request) {
	list, err := s.subs.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	id := r.PathValue("id")
	var known bool
	for _, sub := range list {
		if sub.ID == id {
			known = true
			break
		}
	}
	if !known {
		writeError(w, http.StatusNotFound, "err.subNotFound")
		return
	}
	sub := s.subs.Sync(id)
	writeJSON(w, http.StatusOK, s.subscriptionView(sub))
}
