package events

import (
	"encoding/json"
	"time"
)

type CloudEvent struct {
	SpecVersion     string          `json:"specversion"`
	ID              string          `json:"id"`
	Source          string          `json:"source"`
	Type            string          `json:"type"`
	Subject         string          `json:"subject"`
	Time            string          `json:"time"`
	DataContentType string          `json:"datacontenttype"`
	Data            json.RawMessage `json:"data"`
}

func NewCloudEvent(id, source, eventType, subject string, payload any) ([]byte, error) {
	rawData, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	ce := CloudEvent{
		SpecVersion:     "1.0",
		ID:              id,
		Source:          source,
		Type:            eventType,
		Subject:         subject,
		Time:            time.Now().UTC().Format(time.RFC3339Nano),
		DataContentType: "application/json",
		Data:            rawData,
	}
	return json.Marshal(ce)
}

type UserCreatedData struct {
	UserID   string `json:"user_id"`
	Email    string `json:"email"`
	Username string `json:"username"`
}

type PostCreatedData struct {
	PostID          string `json:"post_id"`
	AuthorID        string `json:"author_id"`
	CreatedAtUnixMs int64  `json:"created_at_unix_ms"`
}

type EngagementLikedData struct {
	PostID     string `json:"post_id"`
	ActorID    string `json:"actor_id"`
	AuthorID   string `json:"author_id"`
	Liked      bool   `json:"liked"`
	TotalLikes int32  `json:"total_likes"`
}

type FollowUpdatedData struct {
	ActorID  string `json:"actor_id"`
	TargetID string `json:"target_id"`
	Status   string `json:"status"`
}
