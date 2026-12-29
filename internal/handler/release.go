package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"onprem_release/internal/anonymize"
	"onprem_release/internal/httpx"
	"onprem_release/internal/model"
)

// TASK R5 — create a public release (admin only).
//
// POST /api/v1/release        body (optional): {"k": 5, "l": 2}
//
//  1. Read k and l from the body; when missing, use the policy values (h.Policy.Release).
//     Tip: decode into  struct{ K *int `json:"k"`; L *int `json:"l"` }  — a nil pointer means "not sent".
//     k must be 2..100 and l must be 1..k, otherwise answer 400.
//     (An empty body is fine: httpx.DecodeJSON returns io.EOF then.)
//  2. Load all participants (h.Store.AllParticipants) and call anonymize.Anonymize
//     with h.Policy.Release, k and l.
//  3. If nothing is left, or the suppressed percentage is above policy
//     release.max_suppression_pct, answer 422 with {"error": "...", "report": <report>}
//     and save nothing: the generalization in policy.json must be adjusted.
//  4. Otherwise save the release (h.Store.SaveRelease: the report and the released
//     rows as JSON text with encoding/json, created by the username in the request
//     context, see model.UserFromContext) and answer 201 {"release_id": ..., "report": <report>}.
//
// Server errors: httpx.ServerError. See docs/API_CONTRACT.md.
func (h *Handler) CreateRelease(w http.ResponseWriter, r *http.Request) {
	var request struct {
		K *int `json:"k"`
		L *int `json:"l"`
	}
	if err := httpx.DecodeJSON(w, r, &request); err != nil && !errors.Is(err, io.EOF) {
		httpx.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if h.Policy == nil {
		httpx.ServerError(w, errors.New("release policy is not configured"))
		return
	}

	releasePolicy := h.Policy.Release
	k, l := releasePolicy.K, releasePolicy.L
	if request.K != nil {
		k = *request.K
	}
	if request.L != nil {
		l = *request.L
	}
	if k < 2 || k > 100 || l < 1 || l > k {
		httpx.Error(w, http.StatusBadRequest, "k must be 2..100 and l must be 1..k")
		return
	}

	participants, err := h.Store.AllParticipants(r.Context())
	if err != nil {
		httpx.ServerError(w, err)
		return
	}
	rows, report := anonymize.Anonymize(participants, releasePolicy, k, l)
	if len(rows) == 0 || report.SuppressedPct > releasePolicy.MaxSuppressionPct {
		httpx.JSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":  "release would suppress too many rows",
			"report": report,
		})
		return
	}

	user, ok := model.UserFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	reportJSON, err := json.Marshal(report)
	if err != nil {
		httpx.ServerError(w, err)
		return
	}
	dataJSON, err := json.Marshal(rows)
	if err != nil {
		httpx.ServerError(w, err)
		return
	}
	releaseID, err := h.Store.SaveRelease(r.Context(), user.Username, string(reportJSON), string(dataJSON))
	if err != nil {
		httpx.ServerError(w, err)
		return
	}

	httpx.JSON(w, http.StatusCreated, struct {
		ReleaseID int              `json:"release_id"`
		Report    anonymize.Report `json:"report"`
	}{ReleaseID: releaseID, Report: report})
}
