package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nexus-social/pkg/events"
	profilev1 "github.com/nexus-social/proto/gen/profile/v1"
	"github.com/nexus-social/services/profile-service/internal/db"
	"github.com/nexus-social/services/profile-service/internal/media"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	defaultUploadExpiry = 15 * time.Minute
	defaultReadExpiry   = 1 * time.Hour
)

// ProfileService implements profilev1.ProfileServiceServer and handles user.created events.
type ProfileService struct {
	profilev1.UnimplementedProfileServiceServer
	queries db.Querier
	media   media.Store
	logger  *slog.Logger
}

// NewProfileService constructs a ProfileService.
func NewProfileService(queries db.Querier, mediaStore media.Store, logger *slog.Logger) *ProfileService {
	return &ProfileService{
		queries: queries,
		media:   mediaStore,
		logger:  logger,
	}
}

func (s *ProfileService) GetProfile(ctx context.Context, req *profilev1.GetProfileRequest) (*profilev1.ProfileResponse, error) {
	uid, err := parsePGUUID(req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}

	p, err := s.queries.GetProfileByUserID(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "profile not found")
		}
		s.logger.Error("get profile failed", "user_id", req.GetUserId(), "error", err)
		return nil, status.Error(codes.Internal, "failed to get profile")
	}

	return &profilev1.ProfileResponse{Profile: s.toProtoProfile(ctx, p)}, nil
}

func (s *ProfileService) BatchGetProfiles(ctx context.Context, req *profilev1.BatchGetProfilesRequest) (*profilev1.BatchGetProfilesResponse, error) {
	ids := make([]pgtype.UUID, 0, len(req.GetUserIds()))
	for _, raw := range req.GetUserIds() {
		uid, err := parsePGUUID(raw)
		if err != nil {
			continue
		}
		ids = append(ids, uid)
	}
	if len(ids) == 0 {
		return &profilev1.BatchGetProfilesResponse{Profiles: map[string]*profilev1.Profile{}}, nil
	}

	rows, err := s.queries.BatchGetProfilesByUserIDs(ctx, ids)
	if err != nil {
		s.logger.Error("batch get profiles failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to batch get profiles")
	}

	out := make(map[string]*profilev1.Profile, len(rows))
	for _, p := range rows {
		pb := s.toProtoProfile(ctx, p)
		out[pb.UserId] = pb
	}
	return &profilev1.BatchGetProfilesResponse{Profiles: out}, nil
}

func (s *ProfileService) UpdateProfile(ctx context.Context, req *profilev1.UpdateProfileRequest) (*profilev1.ProfileResponse, error) {
	uid, err := parsePGUUID(req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}

	p, err := s.queries.UpdateProfile(ctx, db.UpdateProfileParams{
		UserID:      uid,
		DisplayName: strings.TrimSpace(req.GetDisplayName()),
		Bio:         strings.TrimSpace(req.GetBio()),
		AvatarKey:   strings.TrimSpace(req.GetAvatarKey()),
		AddPhotoKey: strings.TrimSpace(req.GetAddPhotoKey()),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "profile not found")
		}
		s.logger.Error("update profile failed", "user_id", req.GetUserId(), "error", err)
		return nil, status.Error(codes.Internal, "failed to update profile")
	}

	return &profilev1.ProfileResponse{Profile: s.toProtoProfile(ctx, p)}, nil
}

func (s *ProfileService) GetPresignedUploadURL(ctx context.Context, req *profilev1.GetPresignedUploadURLRequest) (*profilev1.GetPresignedUploadURLResponse, error) {
	if _, err := parsePGUUID(req.GetUserId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}
	if strings.TrimSpace(req.GetFileName()) == "" {
		return nil, status.Error(codes.InvalidArgument, "file_name is required")
	}
	if s.media == nil {
		return nil, status.Error(codes.Unavailable, "media storage not configured")
	}

	uploadURL, objectKey, readURL, err := s.media.PresignUpload(
		ctx,
		req.GetUserId(),
		req.GetFileName(),
		req.GetContentType(),
		req.GetCategory(),
		defaultUploadExpiry,
	)
	if err != nil {
		s.logger.Error("presign upload failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to generate upload URL")
	}

	return &profilev1.GetPresignedUploadURLResponse{
		UploadUrl:        uploadURL,
		ObjectKey:        objectKey,
		PublicReadUrl:    readURL,
		ExpiresInSeconds: int64(defaultUploadExpiry.Seconds()),
	}, nil
}

func (s *ProfileService) GetPhotos(ctx context.Context, req *profilev1.GetPhotosRequest) (*profilev1.GetPhotosResponse, error) {
	uid, err := parsePGUUID(req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}

	p, err := s.queries.GetProfileByUserID(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "profile not found")
		}
		return nil, status.Error(codes.Internal, "failed to load photos")
	}

	items := make([]*profilev1.PhotoItem, 0, len(p.Photos))
	for _, key := range p.Photos {
		items = append(items, &profilev1.PhotoItem{
			ObjectKey: key,
			SignedUrl: s.resolveMediaURL(ctx, key),
		})
	}
	return &profilev1.GetPhotosResponse{Photos: items}, nil
}

// HandleUserCreatedMessage processes a user.created CloudEvent payload from Kafka.
func (s *ProfileService) HandleUserCreatedMessage(ctx context.Context, raw []byte) error {
	var ce events.CloudEvent
	if err := json.Unmarshal(raw, &ce); err != nil {
		return fmt.Errorf("unmarshal cloudevent: %w", err)
	}
	var data events.UserCreatedData
	if err := json.Unmarshal(ce.Data, &data); err != nil {
		return fmt.Errorf("unmarshal user.created data: %w", err)
	}
	uid, err := parsePGUUID(data.UserID)
	if err != nil {
		return fmt.Errorf("parse user_id %q: %w", data.UserID, err)
	}
	return s.queries.CreateProfileIfNotExists(ctx, db.CreateProfileIfNotExistsParams{
		UserID:      uid,
		Username:    data.Username,
		DisplayName: data.Username,
	})
}

func (s *ProfileService) toProtoProfile(ctx context.Context, p db.UserProfile) *profilev1.Profile {
	photos := make([]string, 0, len(p.Photos))
	for _, key := range p.Photos {
		photos = append(photos, s.resolveMediaURL(ctx, key))
	}
	updatedAt := ""
	if p.UpdatedAt.Valid {
		updatedAt = p.UpdatedAt.Time.UTC().Format(time.RFC3339)
	}
	return &profilev1.Profile{
		UserId:      uuidString(p.UserID),
		Username:    p.Username,
		DisplayName: p.DisplayName,
		Bio:         p.Bio,
		AvatarUrl:   s.resolveMediaURL(ctx, p.AvatarUrl),
		Photos:      photos,
		UpdatedAt:   updatedAt,
	}
}

func (s *ProfileService) resolveMediaURL(ctx context.Context, key string) string {
	if key == "" || s.media == nil {
		return key
	}
	signed, err := s.media.PresignRead(ctx, key, defaultReadExpiry)
	if err != nil {
		return key
	}
	return signed
}

func parsePGUUID(raw string) (pgtype.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return pgtype.UUID{}, err
	}
	return pgtype.UUID{Bytes: id, Valid: true}, nil
}

func uuidString(u pgtype.UUID) string {
	if !u.Valid {
		return ""
	}
	id, err := uuid.FromBytes(u.Bytes[:])
	if err != nil {
		return ""
	}
	return id.String()
}
