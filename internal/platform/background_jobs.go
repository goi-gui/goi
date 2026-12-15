package platform

import (
	"encoding/json"
	"sync"
	"time"
)

type backgroundJobRequest struct {
	Op string `json:"op"`
	ID string `json:"id"`
	At int64  `json:"at,omitempty"`
}

var (
	jobReqMu sync.Mutex
	jobReqs  []string
)

// QueueBackgroundJobRequest asks the generated Android activity to schedule or
// cancel a JobScheduler wake-up for a persistent background job.
func QueueBackgroundJobRequest(op, id string, at time.Time) {
	data, _ := json.Marshal(backgroundJobRequest{Op: op, ID: id, At: at.UnixMilli()})
	jobReqMu.Lock()
	jobReqs = append(jobReqs, string(data))
	jobReqMu.Unlock()
}

// TakeBackgroundJobRequest returns the next queued request once, or "".
func TakeBackgroundJobRequest() string {
	jobReqMu.Lock()
	defer jobReqMu.Unlock()
	if len(jobReqs) == 0 {
		return ""
	}
	req := jobReqs[0]
	jobReqs = jobReqs[1:]
	return req
}
