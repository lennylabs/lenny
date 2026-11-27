// SPDX-License-Identifier: MIT

package sessionserver

import (
	"context"
	"errors"
	"net/http"

	"github.com/lennylabs/lenny/pkg/auth/authmw"
	"github.com/lennylabs/lenny/pkg/auth/callercheck"
	"github.com/lennylabs/lenny/pkg/gateway/seam"
)

// ReplayRefusal is the refusal a replay admission check returns: the status,
// code, message, and details of the envelope the operation itself would have
// written for the same refusal.
type ReplayRefusal struct {
	Status  int
	Code    string
	Message string
	Details map[string]any
}

// Replay admission actions, the clause each refusal message names, as the
// operations that run the same checks name it.
const (
	replayActionCreate   = "cannot create sessions"
	replayActionInteract = "cannot resolve interactions"
)

// replayRefusal runs the replay admission checks for the principal on ctx
// and returns the first refusal, or nil when the replay may proceed. With
// creating set it runs the creating-caller check, whose rejection row
// carries the exchange_type session_mint_replay; with a non-empty action it
// runs the user-invalidation gate and the Article 18 restriction, as the
// operation does. It runs no check of a resource's state, of a quota, or of
// the request body. A failed read refuses with 500 INTERNAL_ERROR, so a
// replay is never returned on a check that could not run.
//
// spec: §11.5 (Idempotency)
func (s *Server) replayRefusal(ctx context.Context, creating bool, action string) *ReplayRefusal {
	if creating {
		if p, ok := authmw.FromContext(ctx); ok {
			err := callercheck.CheckAs(ctx, s.callerCheck, p, s.clock(), callercheck.ExchangeTypeSessionMintReplay)
			var refused *callercheck.Refused
			switch {
			case errors.As(err, &refused):
				return &ReplayRefusal{
					Status: http.StatusForbidden, Code: "FORBIDDEN",
					Message: "the presented bearer cannot create sessions: " + refused.Reason,
				}
			case err != nil:
				return &ReplayRefusal{
					Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR",
					Message: "session-creation caller check failed: " + err.Error(),
				}
			}
		}
	}
	if action == "" {
		return nil
	}
	err := s.activeUserRefusal(ctx, action)
	if err == nil {
		return nil
	}
	if ref, ok := seam.IsRefusal(err); ok {
		return &ReplayRefusal{Status: http.StatusForbidden, Code: ref.Code, Message: ref.Message, Details: ref.Details}
	}
	return &ReplayRefusal{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR", Message: err.Error()}
}

// admitReplay writes the refusal of replayRefusal and reports whether the
// replay may proceed.
func (s *Server) admitReplay(w http.ResponseWriter, r *http.Request, creating bool, action string) bool {
	ref := s.replayRefusal(r.Context(), creating, action)
	if ref == nil {
		return true
	}
	s.writeError(w, ref.Status, ref.Code, ref.Message, ref.Details)
	return false
}

// AdmitCreateReplay is the replay admission of the REST operations that
// create sessions (CreateSession, the environment-scoped CreateSession,
// create-and-start, and derive): the creating-caller check, the
// user-invalidation gate, and the Article 18 restriction. It writes the
// refusal and returns false when a check refuses.
//
// spec: §11.5 (Idempotency)
func (s *Server) AdmitCreateReplay(w http.ResponseWriter, r *http.Request) bool {
	return s.admitReplay(w, r, true, replayActionCreate)
}

// AdmitInteractionReplay is the replay admission of Approve/DenyDelegation:
// the user-invalidation gate and the Article 18 restriction, which the
// interaction resolution routes run. It writes the refusal and returns
// false when a check refuses.
//
// spec: §11.5 (Idempotency)
func (s *Server) AdmitInteractionReplay(w http.ResponseWriter, r *http.Request) bool {
	return s.admitReplay(w, r, false, replayActionInteract)
}

// Session-creating MCP tools whose replay admission AdmitToolReplay runs.
const (
	replayToolCreateSession = "lenny/create_session"
	replayToolDelegateTask  = "lenny/delegate_task"
)

// AdmitToolReplay is the replay admission of an MCP tool call: for
// lenny/create_session, the creating-caller check, the user-invalidation
// gate, and the Article 18 restriction, which the REST create it reaches
// runs; for lenny/delegate_task, the creating-caller check, which the tool
// runs; and no check for any other tool. It returns the refusal, or nil.
//
// spec: §11.5 (Idempotency)
func (s *Server) AdmitToolReplay(ctx context.Context, tool string) *ReplayRefusal {
	switch tool {
	case replayToolCreateSession:
		return s.replayRefusal(ctx, true, replayActionCreate)
	case replayToolDelegateTask:
		return s.replayRefusal(ctx, true, "")
	default:
		return nil
	}
}
