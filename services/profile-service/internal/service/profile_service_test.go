package service

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nexus-social/pkg/events"
	profilev1 "github.com/nexus-social/proto/gen/profile/v1"
	"github.com/nexus-social/services/profile-service/internal/db"
	"github.com/stretchr/testify/require"
)

type memProfileStore struct {
	profiles map[string]db.UserProfile
}

func newMemProfileStore() *memProfileStore {
	return &memProfileStore{profiles: make(map[string]db.UserProfile)}
}

func (m *memProfileStore) CreateProfileIfNotExists(_ context.Context, arg db.CreateProfileIfNotExistsParams) error {
	id := uuidString(arg.UserID)
	if _, ok := m.profiles[id]; ok {
		return nil
	}
	m.profiles[id] = db.UserProfile{
		UserID:      arg.UserID,
		Username:    arg.Username,
		DisplayName: arg.DisplayName,
		Photos:      []string{},
		UpdatedAt:   pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	return nil
}

func (m *memProfileStore) GetProfileByUserID(_ context.Context, userID pgtype.UUID) (db.UserProfile, error) {
	p, ok := m.profiles[uuidString(userID)]
	if !ok {
		return db.UserProfile{}, pgx.ErrNoRows
	}
	return p, nil
}

func (m *memProfileStore) BatchGetProfilesByUserIDs(_ context.Context, ids []pgtype.UUID) ([]db.UserProfile, error) {
	var out []db.UserProfile
	for _, id := range ids {
		if p, ok := m.profiles[uuidString(id)]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memProfileStore) UpdateProfile(_ context.Context, arg db.UpdateProfileParams) (db.UserProfile, error) {
	id := uuidString(arg.UserID)
	p, ok := m.profiles[id]
	if !ok {
		return db.UserProfile{}, pgx.ErrNoRows
	}
	if arg.DisplayName != "" {
		p.DisplayName = arg.DisplayName
	}
	if arg.Bio != "" {
		p.Bio = arg.Bio
	}
	if arg.AvatarKey != "" {
		p.AvatarUrl = arg.AvatarKey
	}
	if arg.AddPhotoKey != "" {
		p.Photos = append(p.Photos, arg.AddPhotoKey)
	}
	p.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	m.profiles[id] = p
	return p, nil
}

type fakeMediaStore struct{}

func (f *fakeMediaStore) PresignUpload(_ context.Context, userID, fileName, _, category string, _ time.Duration) (string, string, string, error) {
	key := category + "/" + userID + "/" + fileName
	return "http://localhost:9000/upload/" + key, key, "http://localhost:9000/read/" + key, nil
}

func (f *fakeMediaStore) PresignRead(_ context.Context, objectKey string, _ time.Duration) (string, error) {
	return "http://localhost:9000/signed/" + objectKey, nil
}

func TestProfileServiceCRUDAndUserCreatedEvent(t *testing.T) {
	store := newMemProfileStore()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewProfileService(store, &fakeMediaStore{}, logger)

	ctx := context.Background()
	uid := uuid.NewString()
	ceBytes, err := events.NewCloudEvent(uuid.NewString(), "auth-service", "user.created", uid, events.UserCreatedData{
		UserID:   uid,
		Email:    "ada@nexus.dev",
		Username: "ada",
	})
	require.NoError(t, err)

	require.NoError(t, svc.HandleUserCreatedMessage(ctx, ceBytes))

	got, err := svc.GetProfile(ctx, &profilev1.GetProfileRequest{UserId: uid})
	require.NoError(t, err)
	require.Equal(t, "ada", got.GetProfile().GetUsername())

	upResp, err := svc.UpdateProfile(ctx, &profilev1.UpdateProfileRequest{
		UserId:      uid,
		DisplayName: "Ada Lovelace",
		Bio:         "Pioneer",
		AddPhotoKey: "media/ada/photo1.png",
	})
	require.NoError(t, err)
	require.Equal(t, "Ada Lovelace", upResp.GetProfile().GetDisplayName())
	require.Len(t, upResp.GetProfile().GetPhotos(), 1)

	batchResp, err := svc.BatchGetProfiles(ctx, &profilev1.BatchGetProfilesRequest{UserIds: []string{uid}})
	require.NoError(t, err)
	require.Contains(t, batchResp.GetProfiles(), uid)

	presignResp, err := svc.GetPresignedUploadURL(ctx, &profilev1.GetPresignedUploadURLRequest{
		UserId:   uid,
		FileName: "pic.png",
		Category: "avatars",
	})
	require.NoError(t, err)
	require.Contains(t, presignResp.GetObjectKey(), "avatars/"+uid)
}
