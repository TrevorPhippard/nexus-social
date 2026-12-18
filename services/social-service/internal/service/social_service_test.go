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
	socialv1 "github.com/nexus-social/proto/gen/social/v1"
	"github.com/nexus-social/services/social-service/internal/db"
	"github.com/stretchr/testify/require"
)

type edgeKey struct {
	userID   string
	friendID string
}

type memSocialStore struct {
	edges  map[edgeKey]db.Friendship
	outbox []db.InsertOutboxEventParams
}

func newMemSocialStore() *memSocialStore {
	return &memSocialStore{
		edges: make(map[edgeKey]db.Friendship),
	}
}

func (m *memSocialStore) WithinTx(_ context.Context, fn func(q db.Querier) error) error {
	return fn(m)
}

func (m *memSocialStore) UpsertFriendship(_ context.Context, arg db.UpsertFriendshipParams) (db.Friendship, error) {
	k := edgeKey{userID: uuidString(arg.UserID), friendID: uuidString(arg.FriendID)}
	if existing, ok := m.edges[k]; ok && existing.Status == "ACCEPTED" && arg.Status == "PENDING" {
		return existing, nil
	}
	f := db.Friendship{
		UserID:        arg.UserID,
		FriendID:      arg.FriendID,
		Status:        arg.Status,
		EstablishedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	m.edges[k] = f
	return f, nil
}

func (m *memSocialStore) AcceptPendingFriendship(_ context.Context, arg db.AcceptPendingFriendshipParams) (db.Friendship, error) {
	k := edgeKey{userID: uuidString(arg.UserID), friendID: uuidString(arg.FriendID)}
	f, ok := m.edges[k]
	if !ok || f.Status != "PENDING" {
		return db.Friendship{}, pgx.ErrNoRows
	}
	f.Status = "ACCEPTED"
	f.EstablishedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	m.edges[k] = f
	return f, nil
}

func (m *memSocialStore) DeleteFriendshipEdge(_ context.Context, arg db.DeleteFriendshipEdgeParams) error {
	u := uuidString(arg.UserID)
	f := uuidString(arg.FriendID)
	delete(m.edges, edgeKey{userID: u, friendID: f})
	if rev, ok := m.edges[edgeKey{userID: f, friendID: u}]; ok && rev.Status == "ACCEPTED" {
		delete(m.edges, edgeKey{userID: f, friendID: u})
	}
	return nil
}

func (m *memSocialStore) GetFriendship(_ context.Context, arg db.GetFriendshipParams) (db.Friendship, error) {
	f, ok := m.edges[edgeKey{userID: uuidString(arg.UserID), friendID: uuidString(arg.FriendID)}]
	if !ok {
		return db.Friendship{}, pgx.ErrNoRows
	}
	return f, nil
}

func (m *memSocialStore) ListAcceptedFriends(_ context.Context, userID pgtype.UUID) ([]db.ListAcceptedFriendsRow, error) {
	uid := uuidString(userID)
	var out []db.ListAcceptedFriendsRow
	for k, f := range m.edges {
		if k.userID == uid && f.Status == "ACCEPTED" {
			out = append(out, db.ListAcceptedFriendsRow{
				FriendID:      f.FriendID,
				Status:        f.Status,
				EstablishedAt: f.EstablishedAt,
			})
		}
	}
	return out, nil
}

func (m *memSocialStore) ListPendingRequestsForUser(_ context.Context, friendID pgtype.UUID) ([]db.ListPendingRequestsForUserRow, error) {
	fid := uuidString(friendID)
	var out []db.ListPendingRequestsForUserRow
	for k, f := range m.edges {
		if k.friendID == fid && f.Status == "PENDING" {
			out = append(out, db.ListPendingRequestsForUserRow{
				UserID:        f.UserID,
				Status:        f.Status,
				EstablishedAt: f.EstablishedAt,
			})
		}
	}
	return out, nil
}

func (m *memSocialStore) ListAcceptedFollowers(_ context.Context, friendID pgtype.UUID) ([]db.ListAcceptedFollowersRow, error) {
	fid := uuidString(friendID)
	var out []db.ListAcceptedFollowersRow
	for k, f := range m.edges {
		if k.friendID == fid && f.Status == "ACCEPTED" {
			out = append(out, db.ListAcceptedFollowersRow{
				UserID:        f.UserID,
				Status:        f.Status,
				EstablishedAt: f.EstablishedAt,
			})
		}
	}
	return out, nil
}

func (m *memSocialStore) InsertOutboxEvent(_ context.Context, arg db.InsertOutboxEventParams) (db.InsertOutboxEventRow, error) {
	m.outbox = append(m.outbox, arg)
	return db.InsertOutboxEventRow{
		ID:        pgtype.UUID{Bytes: uuid.New(), Valid: true},
		CreatedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}, nil
}

func TestSocialServiceWorkflow(t *testing.T) {
	store := newMemSocialStore()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewSocialService(store, logger)

	ctx := context.Background()
	ada := uuid.NewString()
	grace := uuid.NewString()

	// Ada follows Grace -> PENDING
	fResp, err := svc.FollowUser(ctx, &socialv1.FollowUserRequest{ActorId: ada, TargetId: grace})
	require.NoError(t, err)
	require.Equal(t, "PENDING", fResp.GetStatus())

	// Grace sees pending request from Ada
	pending, err := svc.GetPendingRequests(ctx, &socialv1.GetPendingRequestsRequest{UserId: grace})
	require.NoError(t, err)
	require.Len(t, pending.GetEdges(), 1)
	require.Equal(t, ada, pending.GetEdges()[0].GetUserId())

	// Grace accepts Ada's request -> mutual ACCEPTED
	accResp, err := svc.AcceptFriendRequest(ctx, &socialv1.AcceptFriendRequestMsg{ActorId: grace, RequesterId: ada})
	require.NoError(t, err)
	require.Equal(t, "ACCEPTED", accResp.GetStatus())

	isFriend, err := svc.IsFriend(ctx, &socialv1.IsFriendRequest{UserId: ada, TargetId: grace})
	require.NoError(t, err)
	require.True(t, isFriend.GetIsFriend())

	friends, err := svc.GetFriends(ctx, &socialv1.GetFriendsRequest{UserId: ada})
	require.NoError(t, err)
	require.Len(t, friends.GetEdges(), 1)

	followers, err := svc.GetFollowers(ctx, &socialv1.GetFollowersRequest{UserId: grace})
	require.NoError(t, err)
	require.Len(t, followers.GetEdges(), 1)

	// Unfollow removes mutual friendship
	_, err = svc.UnfollowUser(ctx, &socialv1.UnfollowUserRequest{ActorId: ada, TargetId: grace})
	require.NoError(t, err)

	isFriendAfter, err := svc.IsFriend(ctx, &socialv1.IsFriendRequest{UserId: ada, TargetId: grace})
	require.NoError(t, err)
	require.False(t, isFriendAfter.GetIsFriend())
	require.Equal(t, "NONE", isFriendAfter.GetStatus())
	require.Len(t, store.outbox, 3)
}
