package userdto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity/services/userservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// AskToLeaveRequest names who is asked by mail (forge 88k-9).
type AskToLeaveRequest struct {
	UserID uint64 `json:"userId,string"`
}

// Leaver is somebody whose account goes, or went.
type Leaver struct {
	UserID   uint64     `json:"userId,string"`
	Name     string     `json:"name,omitempty"`
	State    string     `json:"state"`
	AskedAt  time.Time  `json:"askedAt"`
	RemoveAt time.Time  `json:"removeAt"`
	DoneAt   *time.Time `json:"doneAt,omitempty"`
	Step     string     `json:"step,omitempty"`
	Error    string     `json:"error,omitempty"`
	OnAsk    bool       `json:"onAsk,omitempty"`
}

type LeaversResponse struct {
	rest.Status
	Leavers []Leaver `json:"leavers"`
}

func LeaversResponseFrom(resp userservice.LeaversResponse) LeaversResponse {
	out := LeaversResponse{Status: rest.StatusFrom(resp.Common), Leavers: []Leaver{}}
	for _, l := range resp.Leavers {
		out.Leavers = append(out.Leavers, Leaver(l))
	}
	return out
}
