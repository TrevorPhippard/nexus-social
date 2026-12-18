package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexus-social/pkg/events"
	feedv1 "github.com/nexus-social/proto/gen/feed/v1"
	socialv1 "github.com/nexus-social/proto/gen/social/v1"
	"github.com/nexus-social/services/feed-service/internal/cache"
	"github.com/nexus-social/services/feed-service/internal/db"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Store abstracts transactional and non-transactional persistence for FeedService.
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

// SocialReader abstracts the subset of social-service RPCs used by feed-service.
type SocialReader interface {
	GetFriends(ctx context.Context, in *socialv1.GetFriendsRequest, opts ...grpc.CallOption) (*socialv1.UserListResponse, error)
	GetFollowers(ctx context.Context, in *socialv1.GetFollowersRequest, opts ...grpc.CallOption) (*socialv1.UserListResponse, error)
}

// FeedService implements feedv1.FeedServiceServer and processes post.created fan-out events.
type FeedService struct {
	feedv1.UnimplementedFeedServiceServer
	store  Store
	cache  cache.TimelineCache
	social SocialReader
	logger *slog.Logger
}

// NewFeedService constructs a FeedService.
func NewFeedService(store Store, timelineCache cache.TimelineCache, social SocialReader, logger *slog.Logger) *FeedService {
	return &FeedService{
		store:  store,
		cache:  timelineCache,
		social: social,
		logger: logger,
	}
}

func (s *FeedService) PostActivity(ctx context.Context, req *feedv1.PostActivityRequest) (*feedv1.PostResponse, error) {
	authorID, err := parsePGUUID(req.GetAuthorId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid author_id")
	}
	content := strings.TrimSpace(req.GetContent())
	if content == "" {
		return nil, status.Error(codes.InvalidArgument, "content is required")
	}

	var created db.Post
	err = s.store.WithinTx(ctx, func(q db.Querier) error {
		p, err := q.CreatePost(ctx, db.CreatePostParams{
			AuthorID: authorID,
			Content:  content,
			MediaKey: strings.TrimSpace(req.GetMediaKey()),
		})
		if err != nil {
			return err
		}
		created = p

		postIDStr := uuidString(p.ID)
		authorIDStr := uuidString(p.AuthorID)
		cePayload, err := events.NewCloudEvent(
			uuid.NewString(),
			"feed-service",
			"post.created",
			postIDStr,
			events.PostCreatedData{
				PostID:          postIDStr,
				AuthorID:        authorIDStr,
				CreatedAtUnixMs: p.CreatedAt.Time.UTC().UnixMilli(),
			},
		)
		if err != nil {
			return fmt.Errorf("marshal post.created event: %w", err)
		}

		_, err = q.InsertOutboxEvent(ctx, db.InsertOutboxEventParams{
			AggregateType: "post",
			AggregateID:   postIDStr,
			EventType:     "post.created",
			Topic:         "post.created",
			Payload:       cePayload,
		})
		return err
	})
	if err != nil {
		s.logger.Error("post activity failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to create post")
	}

	if s.cache != nil {
		if err := s.cache.AddToFeed(ctx, uuidString(created.AuthorID), uuidString(created.ID), created.CreatedAt.Time.UTC().UnixMilli()); err != nil {
			s.logger.Warn("failed to warm author Redis feed", "error", err)
		}
	}

	return &feedv1.PostResponse{
		Post: toProtoPost(created, false),
	}, nil
}

func (s *FeedService) GetHomeFeed(ctx context.Context, req *feedv1.GetHomeFeedRequest) (*feedv1.GetHomeFeedResponse, error) {
	userIDStr := strings.TrimSpace(req.GetUserId())
	userID, err := parsePGUUID(userIDStr)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}

	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	cursor := strings.TrimSpace(req.GetCursor())

	var posts []db.Post
	var postIDs []string
	if s.cache != nil {
		ids, err := s.cache.GetFeedRange(ctx, userIDStr, cursor, int64(limit+1))
		if err != nil {
			s.logger.Warn("redis feed read failed, falling back to postgres", "error", err)
		} else {
			postIDs = ids
		}
	}

	if len(postIDs) > 0 {
		pgIDs := make([]pgtype.UUID, 0, len(postIDs))
		for _, id := range postIDs {
			if parsed, err := parsePGUUID(id); err == nil {
				pgIDs = append(pgIDs, parsed)
			}
		}
		if len(pgIDs) > 0 {
			posts, err = s.store.GetPostsByIDs(ctx, pgIDs)
			if err != nil {
				s.logger.Error("hydrate posts by IDs failed", "error", err)
				return nil, status.Error(codes.Internal, "failed to load feed posts")
			}
		}
	} else {
		// Cold cache or empty Redis: query Postgres for self + friends' posts and backfill Redis on first page.
		authorIDs := []pgtype.UUID{userID}
		if s.social != nil {
			resp, err := s.social.GetFriends(ctx, &socialv1.GetFriendsRequest{UserId: userIDStr})
			if err != nil {
				s.logger.Warn("social GetFriends failed during feed fallback", "error", err)
			} else {
				for _, edge := range resp.GetEdges() {
					if fid, err := parsePGUUID(edge.GetUserId()); err == nil {
						authorIDs = append(authorIDs, fid)
					}
				}
			}
		}

		beforeTime := time.Now().UTC().Add(time.Minute)
		if cursor != "" {
			ms, err := strconv.ParseInt(cursor, 10, 64)
			if err != nil {
				return nil, status.Error(codes.InvalidArgument, "invalid cursor")
			}
			beforeTime = time.UnixMilli(ms).UTC()
		}

		posts, err = s.store.ListPostsByAuthors(ctx, db.ListPostsByAuthorsParams{
			Column1:   authorIDs,
			CreatedAt: pgtype.Timestamptz{Time: beforeTime, Valid: true},
			Limit:     int32(limit + 1),
		})
		if err != nil {
			s.logger.Error("list posts by authors failed", "error", err)
			return nil, status.Error(codes.Internal, "failed to load feed posts")
		}

		if cursor == "" && s.cache != nil {
			for _, p := range posts {
				_ = s.cache.AddToFeed(ctx, userIDStr, uuidString(p.ID), p.CreatedAt.Time.UTC().UnixMilli())
			}
		}
	}

	hasMore := len(posts) > limit
	if hasMore {
		posts = posts[:limit]
	}

	likedMap := make(map[string]bool)
	if len(posts) > 0 {
		pgIDs := make([]pgtype.UUID, 0, len(posts))
		for _, p := range posts {
			pgIDs = append(pgIDs, p.ID)
		}
		likedIDs, err := s.store.ListLikedPostIDsByUser(ctx, db.ListLikedPostIDsByUserParams{
			UserID:  userID,
			Column2: pgIDs,
		})
		if err == nil {
			for _, lid := range likedIDs {
				likedMap[uuidString(lid)] = true
			}
		}
	}

	protoPosts := make([]*feedv1.Post, 0, len(posts))
	for _, p := range posts {
		pid := uuidString(p.ID)
		protoPosts = append(protoPosts, toProtoPost(p, likedMap[pid]))
	}

	nextCursor := ""
	if hasMore && len(posts) > 0 {
		last := posts[len(posts)-1]
		if last.CreatedAt.Valid {
			nextCursor = strconv.FormatInt(last.CreatedAt.Time.UTC().UnixMilli(), 10)
		}
	}

	return &feedv1.GetHomeFeedResponse{
		Posts:      protoPosts,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

func (s *FeedService) PostComment(ctx context.Context, req *feedv1.PostCommentRequest) (*feedv1.CommentResponse, error) {
	postID, err := parsePGUUID(req.GetPostId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid post_id")
	}
	authorID, err := parsePGUUID(req.GetAuthorId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid author_id")
	}
	content := strings.TrimSpace(req.GetContent())
	if content == "" {
		return nil, status.Error(codes.InvalidArgument, "content is required")
	}

	var parentID pgtype.UUID
	if strings.TrimSpace(req.GetParentId()) != "" {
		parentID, err = parsePGUUID(req.GetParentId())
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid parent_id")
		}
	}

	var created db.Comment
	err = s.store.WithinTx(ctx, func(q db.Querier) error {
		if _, err := q.GetPostByID(ctx, postID); err != nil {
			return err
		}
		c, err := q.CreateComment(ctx, db.CreateCommentParams{
			PostID:   postID,
			AuthorID: authorID,
			ParentID: parentID,
			Content:  content,
		})
		if err != nil {
			return err
		}
		created = c
		return q.IncrementCommentCount(ctx, postID)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "post not found")
		}
		s.logger.Error("post comment failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to create comment")
	}

	return &feedv1.CommentResponse{
		Comment: toProtoComment(created),
	}, nil
}

func (s *FeedService) LikePost(ctx context.Context, req *feedv1.LikePostRequest) (*feedv1.LikePostResponse, error) {
	postID, err := parsePGUUID(req.GetPostId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid post_id")
	}
	userID, err := parsePGUUID(req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user_id")
	}

	var liked bool
	var likeCount int32

	err = s.store.WithinTx(ctx, func(q db.Querier) error {
		alreadyLiked, err := q.HasUserLikedPost(ctx, db.HasUserLikedPostParams{
			PostID: postID,
			UserID: userID,
		})
		if err != nil {
			return err
		}

		var delta int32
		if alreadyLiked {
			if err := q.DeletePostLike(ctx, db.DeletePostLikeParams{PostID: postID, UserID: userID}); err != nil {
				return err
			}
			delta = -1
			liked = false
		} else {
			if err := q.InsertPostLike(ctx, db.InsertPostLikeParams{PostID: postID, UserID: userID}); err != nil {
				return err
			}
			delta = 1
			liked = true
		}

		updated, err := q.AdjustPostLikeCount(ctx, db.AdjustPostLikeCountParams{
			Delta: delta,
			ID:    postID,
		})
		if err != nil {
			return err
		}
		likeCount = updated.LikeCount

		postIDStr := uuidString(updated.ID)
		cePayload, err := events.NewCloudEvent(
			uuid.NewString(),
			"feed-service",
			"engagement.liked",
			postIDStr,
			events.EngagementLikedData{
				PostID:     postIDStr,
				ActorID:    req.GetUserId(),
				AuthorID:   uuidString(updated.AuthorID),
				Liked:      liked,
				TotalLikes: likeCount,
			},
		)
		if err != nil {
			return fmt.Errorf("marshal engagement.liked event: %w", err)
		}

		_, err = q.InsertOutboxEvent(ctx, db.InsertOutboxEventParams{
			AggregateType: "post",
			AggregateID:   postIDStr,
			EventType:     "engagement.liked",
			Topic:         "engagement.liked",
			Payload:       cePayload,
		})
		return err
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "post not found")
		}
		s.logger.Error("like post failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to toggle like")
	}

	return &feedv1.LikePostResponse{
		PostId:    req.GetPostId(),
		LikeCount: likeCount,
		Liked:     liked,
	}, nil
}

func (s *FeedService) GetPostComments(ctx context.Context, req *feedv1.GetPostCommentsRequest) (*feedv1.GetPostCommentsResponse, error) {
	postID, err := parsePGUUID(req.GetPostId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid post_id")
	}
	rows, err := s.store.ListCommentsByPostID(ctx, postID)
	if err != nil {
		s.logger.Error("list comments failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to get comments")
	}
	out := make([]*feedv1.Comment, 0, len(rows))
	for _, c := range rows {
		out = append(out, toProtoComment(c))
	}
	return &feedv1.GetPostCommentsResponse{Comments: out}, nil
}

// HandlePostCreatedMessage fans out a newly created post to the author's followers' Redis timelines.
func (s *FeedService) HandlePostCreatedMessage(ctx context.Context, raw []byte) error {
	var ce events.CloudEvent
	if err := json.Unmarshal(raw, &ce); err != nil {
		return fmt.Errorf("unmarshal cloudevent: %w", err)
	}
	var data events.PostCreatedData
	if err := json.Unmarshal(ce.Data, &data); err != nil {
		return fmt.Errorf("unmarshal post.created data: %w", err)
	}
	if s.cache == nil {
		return nil
	}

	if err := s.cache.AddToFeed(ctx, data.AuthorID, data.PostID, data.CreatedAtUnixMs); err != nil {
		return fmt.Errorf("add post to author feed: %w", err)
	}

	if s.social != nil {
		resp, err := s.social.GetFollowers(ctx, &socialv1.GetFollowersRequest{UserId: data.AuthorID})
		if err != nil {
			return fmt.Errorf("get followers for fan-out: %w", err)
		}
		for _, edge := range resp.GetEdges() {
			if err := s.cache.AddToFeed(ctx, edge.GetUserId(), data.PostID, data.CreatedAtUnixMs); err != nil {
				s.logger.Warn("fan-out add to follower feed failed", "follower_id", edge.GetUserId(), "error", err)
			}
		}
	}
	return nil
}

func toProtoPost(p db.Post, likedByMe bool) *feedv1.Post {
	createdAt := ""
	if p.CreatedAt.Valid {
		createdAt = p.CreatedAt.Time.UTC().Format(time.RFC3339)
	}
	return &feedv1.Post{
		Id:           uuidString(p.ID),
		AuthorId:     uuidString(p.AuthorID),
		Content:      p.Content,
		MediaUrl:     p.MediaKey,
		LikeCount:    p.LikeCount,
		CommentCount: p.CommentCount,
		LikedByMe:    likedByMe,
		CreatedAt:    createdAt,
	}
}

func toProtoComment(c db.Comment) *feedv1.Comment {
	createdAt := ""
	if c.CreatedAt.Valid {
		createdAt = c.CreatedAt.Time.UTC().Format(time.RFC3339)
	}
	return &feedv1.Comment{
		Id:        uuidString(c.ID),
		PostId:    uuidString(c.PostID),
		AuthorId:  uuidString(c.AuthorID),
		ParentId:  uuidString(c.ParentID),
		Content:   c.Content,
		CreatedAt: createdAt,
	}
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
