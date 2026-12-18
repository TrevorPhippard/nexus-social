package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexus-social/pkg/events"
	socialv1 "github.com/nexus-social/proto/gen/social/v1"
	"github.com/nexus-social/services/social-service/internal/db"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Store abstracts transactional persistence for SocialService.
type Store interface {
	db.Querier
	WithinTx(ctx context.Context, fn func(q db.Querier) error) error
}

// PGStore implements Store backed by pgxpool.Pool.
type PGStore struct {
	*db.Queries
	pool *pgxpool.Pool
}

// NewPGStore creates a PGStore.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{
		Queries: db.New(pool),
		pool:    pool,
	}
}

func (s *PGStore) WithinTx(ctx context.Context, fn func(q db.Querier) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()
	if err := fn(db.New(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SocialService implements socialv1.SocialServiceServer.
type SocialService struct {
	socialv1.UnimplementedSocialServiceServer
	store  Store
	logger *slog.Logger
}

// NewSocialService creates a SocialService.
func NewSocialService(store Store, logger *slog.Logger) *SocialService {
	return &SocialService{
		store:  store,
		logger: logger,
	}
}

func (s *SocialService) FollowUser(ctx context.Context, req *socialv1.FollowUserRequest) (*socialv1.FollowResponse, error) {
	actorID, err := parsePGUUID(req.GetActorId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid actor_id")
	}
	targetID, err := parsePGUUID(req.GetTargetId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid target_id")
	}
	if actorID == targetID {
		return nil, status.Error(codes.InvalidArgument, "cannot follow yourself")
	}

	var resultStatus string
	err = s.store.WithinTx(ctx, func(q db.Querier) error {
		row, err := q.UpsertFriendship(ctx, db.UpsertFriendshipParams{
			UserID:   actorID,
			FriendID: targetID,
			Status:   "PENDING",
		})
		if err != nil {
			return err
		}
		resultStatus = row.Status
		return emitFollowEvent(ctx, q, req.GetActorId(), req.GetTargetId(), row.Status)
	})
	if err != nil {
		s.logger.Error("follow user failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to follow user")
	}

	return &socialv1.FollowResponse{
		Success: true,
		Status:  resultStatus,
	}, nil
}

func (s *SocialService) UnfollowUser(ctx context.Context, req *socialv1.UnfollowUserRequest) (*socialv1.FollowResponse, error) {
	actorID, err := parsePGUUID(req.GetActorId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid actor_id")
	}
	targetID, err := parsePGUUID(req.GetTargetId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid target_id")
	}

	err = s.store.WithinTx(ctx, func(q db.Querier) error {
		if err := q.DeleteFriendshipEdge(ctx, db.DeleteFriendshipEdgeParams{
			UserID:   actorID,
			FriendID: targetID,
		}); err != nil {
			return err
		}
		return emitFollowEvent(ctx, q, req.GetActorId(), req.GetTargetId(), "UNFOLLOWED")
	})
	if err != nil {
		s.logger.Error("unfollow user failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to unfollow user")
	}

	return &socialv1.FollowResponse{
		Success: true,
		Status:  "NONE",
	}, nil
}

func (s *SocialService) AcceptFriendRequest(ctx context.Context, req *socialv1.AcceptFriendRequestMsg) (*socialv1.FollowResponse, error) {
	actorID, err := parsePGUUID(req.GetActorId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid actor_id")
	}
	requesterID, err := parsePGUUID(req.GetRequesterId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid requester_id")
	}
	if actorID == requesterID {
		return nil, status.Error(codes.InvalidArgument, "cannot accept request from yourself")
	}

	err = s.store.WithinTx(ctx, func(q db.Querier) error {
		if _, err := q.AcceptPendingFriendship(ctx, db.AcceptPendingFriendshipParams{
			UserID:   requesterID,
			FriendID: actorID,
		}); err != nil {
			return err
		}
		if _, err := q.UpsertFriendship(ctx, db.UpsertFriendshipParams{
			UserID:   actorID,
			FriendID: requesterID,
			Status:   "ACCEPTED",
		}); err != nil {
			return err
		}
		return emitFollowEvent(ctx, q, req.GetActorId(), req.GetRequesterId(), "ACCEPTED")
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "pending friend request not found")
		}
		s.logger.Error("accept friend request failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to accept friend request")
	}

	return &socialv1.FollowResponse{
		Success: true,
		Status:  "ACCEPTED",
	}, nil
}

func (s *SocialService) GetFriends(ctx context.Context, req *socialv1.GetFriendsRequest) (*socialv1.UserListResponse, error) {
	uid, err := parsePGUUID(req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}
	rows, err := s.store.ListAcceptedFriends(ctx, uid)
	if err != nil {
		s.logger.Error("list friends failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to list friends")
	}
	edges := make([]*socialv1.RelationshipEdge, 0, len(rows))
	for _, r := range rows {
		edges = append(edges, &socialv1.RelationshipEdge{
			UserId:        uuidString(r.FriendID),
			Status:        r.Status,
			EstablishedAt: formatTimestamp(r.EstablishedAt),
		})
	}
	return &socialv1.UserListResponse{Edges: edges}, nil
}

func (s *SocialService) GetPendingRequests(ctx context.Context, req *socialv1.GetPendingRequestsRequest) (*socialv1.UserListResponse, error) {
	uid, err := parsePGUUID(req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}
	rows, err := s.store.ListPendingRequestsForUser(ctx, uid)
	if err != nil {
		s.logger.Error("list pending requests failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to list pending requests")
	}
	edges := make([]*socialv1.RelationshipEdge, 0, len(rows))
	for _, r := range rows {
		edges = append(edges, &socialv1.RelationshipEdge{
			UserId:        uuidString(r.UserID),
			Status:        r.Status,
			EstablishedAt: formatTimestamp(r.EstablishedAt),
		})
	}
	return &socialv1.UserListResponse{Edges: edges}, nil
}

func (s *SocialService) GetFollowers(ctx context.Context, req *socialv1.GetFollowersRequest) (*socialv1.UserListResponse, error) {
	uid, err := parsePGUUID(req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}
	rows, err := s.store.ListAcceptedFollowers(ctx, uid)
	if err != nil {
		s.logger.Error("list followers failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to list followers")
	}
	edges := make([]*socialv1.RelationshipEdge, 0, len(rows))
	for _, r := range rows {
		edges = append(edges, &socialv1.RelationshipEdge{
			UserId:        uuidString(r.UserID),
			Status:        r.Status,
			EstablishedAt: formatTimestamp(r.EstablishedAt),
		})
	}
	return &socialv1.UserListResponse{Edges: edges}, nil
}

func (s *SocialService) IsFriend(ctx context.Context, req *socialv1.IsFriendRequest) (*socialv1.IsFriendResponse, error) {
	uid, err := parsePGUUID(req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}
	targetID, err := parsePGUUID(req.GetTargetId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid target_id")
	}
	row, err := s.store.GetFriendship(ctx, db.GetFriendshipParams{
		UserID:   uid,
		FriendID: targetID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &socialv1.IsFriendResponse{
				IsFriend: false,
				Status:   "NONE",
			}, nil
		}
		s.logger.Error("is friend query failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to check friendship")
	}
	return &socialv1.IsFriendResponse{
		IsFriend: row.Status == "ACCEPTED",
		Status:   row.Status,
	}, nil
}

func emitFollowEvent(ctx context.Context, q db.Querier, actorID, targetID, relStatus string) error {
	payload, err := events.NewCloudEvent(
		uuid.NewString(),
		"social-service",
		"follow.updated",
		actorID,
		events.FollowUpdatedData{
			ActorID:  actorID,
			TargetID: targetID,
			Status:   relStatus,
		},
	)
	if err != nil {
		return fmt.Errorf("marshal follow.updated event: %w", err)
	}
	_, err = q.InsertOutboxEvent(ctx, db.InsertOutboxEventParams{
		AggregateType: "friendship",
		AggregateID:   actorID + ":" + targetID,
		EventType:     "follow.updated",
		Topic:         "follow.updated",
		Payload:       payload,
	})
	return err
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

func formatTimestamp(ts pgtype.Timestamptz) string {
	if !ts.Valid {
		return ""
	}
	return ts.Time.UTC().Format(time.RFC3339)
}
