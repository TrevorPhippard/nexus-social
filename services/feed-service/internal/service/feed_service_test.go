package service

import (
	"context"
	"io"
	"log/slog"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nexus-social/pkg/events"
	feedv1 "github.com/nexus-social/proto/gen/feed/v1"
	socialv1 "github.com/nexus-social/proto/gen/social/v1"
	"github.com/nexus-social/services/feed-service/internal/db"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type memFeedStore struct {
	posts    map[string]db.Post
	comments map[string][]db.Comment
	likes    map[string]map[string]bool
	outbox   []db.InsertOutboxEventParams
}

func newMemFeedStore() *memFeedStore {
	return &memFeedStore{
		posts:    make(map[string]db.Post),
		comments: make(map[string][]db.Comment),
		likes:    make(map[string]map[string]bool),
	}
}

func (m *memFeedStore) WithinTx(_ context.Context, fn func(q db.Querier) error) error {
	return fn(m)
}

func (m *memFeedStore) CreatePost(_ context.Context, arg db.CreatePostParams) (db.Post, error) {
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	p := db.Post{
		ID:        id,
		AuthorID:  arg.AuthorID,
		Content:   arg.Content,
		MediaKey:  arg.MediaKey,
		CreatedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	m.posts[uuidString(id)] = p
	return p, nil
}

func (m *memFeedStore) GetPostByID(_ context.Context, id pgtype.UUID) (db.Post, error) {
	p, ok := m.posts[uuidString(id)]
	if !ok {
		return db.Post{}, pgx.ErrNoRows
	}
	return p, nil
}

func (m *memFeedStore) GetPostsByIDs(_ context.Context, ids []pgtype.UUID) ([]db.Post, error) {
	var out []db.Post
	for _, id := range ids {
		if p, ok := m.posts[uuidString(id)]; ok {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Time.After(out[j].CreatedAt.Time)
	})
	return out, nil
}

func (m *memFeedStore) ListPostsByAuthors(_ context.Context, arg db.ListPostsByAuthorsParams) ([]db.Post, error) {
	allowed := make(map[string]bool)
	for _, id := range arg.Column1 {
		allowed[uuidString(id)] = true
	}
	var out []db.Post
	for _, p := range m.posts {
		if allowed[uuidString(p.AuthorID)] && p.CreatedAt.Time.Before(arg.CreatedAt.Time) {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Time.After(out[j].CreatedAt.Time)
	})
	if int32(len(out)) > arg.Limit {
		out = out[:arg.Limit]
	}
	return out, nil
}

func (m *memFeedStore) CreateComment(_ context.Context, arg db.CreateCommentParams) (db.Comment, error) {
	c := db.Comment{
		ID:        pgtype.UUID{Bytes: uuid.New(), Valid: true},
		PostID:    arg.PostID,
		AuthorID:  arg.AuthorID,
		ParentID:  arg.ParentID,
		Content:   arg.Content,
		CreatedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	pid := uuidString(arg.PostID)
	m.comments[pid] = append(m.comments[pid], c)
	return c, nil
}

func (m *memFeedStore) IncrementCommentCount(_ context.Context, id pgtype.UUID) error {
	pid := uuidString(id)
	p := m.posts[pid]
	p.CommentCount++
	m.posts[pid] = p
	return nil
}

func (m *memFeedStore) ListCommentsByPostID(_ context.Context, postID pgtype.UUID) ([]db.Comment, error) {
	return m.comments[uuidString(postID)], nil
}

func (m *memFeedStore) HasUserLikedPost(_ context.Context, arg db.HasUserLikedPostParams) (bool, error) {
	pid := uuidString(arg.PostID)
	uid := uuidString(arg.UserID)
	return m.likes[pid][uid], nil
}

func (m *memFeedStore) InsertPostLike(_ context.Context, arg db.InsertPostLikeParams) error {
	pid := uuidString(arg.PostID)
	uid := uuidString(arg.UserID)
	if m.likes[pid] == nil {
		m.likes[pid] = make(map[string]bool)
	}
	m.likes[pid][uid] = true
	return nil
}

func (m *memFeedStore) DeletePostLike(_ context.Context, arg db.DeletePostLikeParams) error {
	delete(m.likes[uuidString(arg.PostID)], uuidString(arg.UserID))
	return nil
}

func (m *memFeedStore) AdjustPostLikeCount(_ context.Context, arg db.AdjustPostLikeCountParams) (db.AdjustPostLikeCountRow, error) {
	pid := uuidString(arg.ID)
	p, ok := m.posts[pid]
	if !ok {
		return db.AdjustPostLikeCountRow{}, pgx.ErrNoRows
	}
	p.LikeCount += arg.Delta
	if p.LikeCount < 0 {
		p.LikeCount = 0
	}
	m.posts[pid] = p
	return db.AdjustPostLikeCountRow{ID: p.ID, AuthorID: p.AuthorID, LikeCount: p.LikeCount}, nil
}

func (m *memFeedStore) ListLikedPostIDsByUser(_ context.Context, arg db.ListLikedPostIDsByUserParams) ([]pgtype.UUID, error) {
	uid := uuidString(arg.UserID)
	var out []pgtype.UUID
	for _, pid := range arg.Column2 {
		if m.likes[uuidString(pid)][uid] {
			out = append(out, pid)
		}
	}
	return out, nil
}

func (m *memFeedStore) InsertOutboxEvent(_ context.Context, arg db.InsertOutboxEventParams) (db.InsertOutboxEventRow, error) {
	m.outbox = append(m.outbox, arg)
	return db.InsertOutboxEventRow{
		ID:        pgtype.UUID{Bytes: uuid.New(), Valid: true},
		CreatedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}, nil
}

type memFeedItem struct {
	postID  string
	scoreMs int64
}

type memTimelineCache struct {
	feeds map[string][]memFeedItem
}

func newMemTimelineCache() *memTimelineCache {
	return &memTimelineCache{feeds: make(map[string][]memFeedItem)}
}

func (m *memTimelineCache) AddToFeed(_ context.Context, userID, postID string, scoreMs int64) error {
	items := m.feeds[userID]
	for i := range items {
		if items[i].postID == postID {
			items[i].scoreMs = scoreMs
			m.feeds[userID] = items
			return nil
		}
	}
	items = append(items, memFeedItem{postID: postID, scoreMs: scoreMs})
	sort.Slice(items, func(i, j int) bool { return items[i].scoreMs > items[j].scoreMs })
	m.feeds[userID] = items
	return nil
}

func (m *memTimelineCache) GetFeedRange(_ context.Context, userID, maxScoreExclusive string, count int64) ([]string, error) {
	items := m.feeds[userID]
	var maxScore int64 = 1<<62 - 1
	if maxScoreExclusive != "" {
		parsed, err := strconv.ParseInt(maxScoreExclusive, 10, 64)
		if err != nil {
			return nil, err
		}
		maxScore = parsed
	}
	var out []string
	for _, it := range items {
		if maxScoreExclusive != "" && it.scoreMs >= maxScore {
			continue
		}
		out = append(out, it.postID)
		if int64(len(out)) >= count {
			break
		}
	}
	return out, nil
}

type fakeSocialReader struct {
	followers map[string][]string
}

func (f *fakeSocialReader) GetFriends(_ context.Context, in *socialv1.GetFriendsRequest, _ ...grpc.CallOption) (*socialv1.UserListResponse, error) {
	return f.toResp(f.followers[in.GetUserId()]), nil
}

func (f *fakeSocialReader) GetFollowers(_ context.Context, in *socialv1.GetFollowersRequest, _ ...grpc.CallOption) (*socialv1.UserListResponse, error) {
	return f.toResp(f.followers[in.GetUserId()]), nil
}

func (f *fakeSocialReader) toResp(ids []string) *socialv1.UserListResponse {
	edges := make([]*socialv1.RelationshipEdge, 0, len(ids))
	for _, id := range ids {
		edges = append(edges, &socialv1.RelationshipEdge{UserId: id, Status: "ACCEPTED"})
	}
	return &socialv1.UserListResponse{Edges: edges}
}

func TestFeedServicePostFanoutLikeAndComment(t *testing.T) {
	store := newMemFeedStore()
	tlCache := newMemTimelineCache()
	ada := uuid.NewString()
	grace := uuid.NewString()
	social := &fakeSocialReader{
		followers: map[string][]string{
			ada:   {grace},
			grace: {ada},
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewFeedService(store, tlCache, social, logger)

	ctx := context.Background()

	// Ada creates a post
	postResp, err := svc.PostActivity(ctx, &feedv1.PostActivityRequest{
		AuthorId: ada,
		Content:  "Hello Nexus!",
		MediaKey: "media/ada/img.png",
	})
	require.NoError(t, err)
	postID := postResp.GetPost().GetId()
	require.Len(t, store.outbox, 1)
	require.Equal(t, "post.created", store.outbox[0].Topic)

	// Simulate Kafka fan-out of post.created
	ceBytes, err := events.NewCloudEvent(uuid.NewString(), "feed-service", "post.created", postID, events.PostCreatedData{
		PostID:          postID,
		AuthorID:        ada,
		CreatedAtUnixMs: time.Now().UTC().UnixMilli(),
	})
	require.NoError(t, err)
	require.NoError(t, svc.HandlePostCreatedMessage(ctx, ceBytes))

	// Grace sees Ada's post in her home feed
	feedResp, err := svc.GetHomeFeed(ctx, &feedv1.GetHomeFeedRequest{UserId: grace, Limit: 10})
	require.NoError(t, err)
	require.Len(t, feedResp.GetPosts(), 1)
	require.Equal(t, postID, feedResp.GetPosts()[0].GetId())
	require.False(t, feedResp.GetPosts()[0].GetLikedByMe())

	// Grace likes the post
	likeResp, err := svc.LikePost(ctx, &feedv1.LikePostRequest{PostId: postID, UserId: grace})
	require.NoError(t, err)
	require.True(t, likeResp.GetLiked())
	require.Equal(t, int32(1), likeResp.GetLikeCount())

	// Grace comments on the post
	commentResp, err := svc.PostComment(ctx, &feedv1.PostCommentRequest{
		PostId:   postID,
		AuthorId: grace,
		Content:  "Great insight!",
	})
	require.NoError(t, err)
	require.Equal(t, "Great insight!", commentResp.GetComment().GetContent())

	commentsResp, err := svc.GetPostComments(ctx, &feedv1.GetPostCommentsRequest{PostId: postID})
	require.NoError(t, err)
	require.Len(t, commentsResp.GetComments(), 1)

	// Toggle like off
	unlikeResp, err := svc.LikePost(ctx, &feedv1.LikePostRequest{PostId: postID, UserId: grace})
	require.NoError(t, err)
	require.False(t, unlikeResp.GetLiked())
	require.Equal(t, int32(0), unlikeResp.GetLikeCount())
}
