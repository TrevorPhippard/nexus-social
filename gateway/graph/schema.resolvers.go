package graph

import (
	"context"
	"errors"
	"strings"

	"github.com/nexus-social/gateway/graph/model"
	"github.com/nexus-social/gateway/internal/auth"
	"github.com/nexus-social/gateway/internal/dataloader"
	authv1 "github.com/nexus-social/proto/gen/auth/v1"
	feedv1 "github.com/nexus-social/proto/gen/feed/v1"
	profilev1 "github.com/nexus-social/proto/gen/profile/v1"
	socialv1 "github.com/nexus-social/proto/gen/social/v1"
)

func requireAuth(ctx context.Context) (*auth.Identity, error) {
	id, ok := auth.IdentityFromContext(ctx)
	if !ok {
		return nil, errors.New("authentication required")
	}
	return id, nil
}

func (r *Resolver) loadProfile(ctx context.Context, userID string) (*model.Profile, error) {
	if loader, ok := dataloader.ProfileLoaderFromContext(ctx); ok {
		p, err := loader.Load(ctx, userID)
		if err != nil {
			return nil, err
		}
		if p == nil {
			return fallbackProfile(userID), nil
		}
		return protoToModelProfile(p, false, "NONE"), nil
	}

	resp, err := r.Profile.GetProfile(ctx, &profilev1.GetProfileRequest{UserId: userID})
	if err != nil {
		return fallbackProfile(userID), nil
	}
	return protoToModelProfile(resp.GetProfile(), false, "NONE"), nil
}

// Author is the resolver for the author field on Comment.
func (r *commentResolver) Author(ctx context.Context, obj *model.Comment) (*model.Profile, error) {
	return r.loadProfile(ctx, obj.AuthorID)
}

// User is the resolver for the user field on FriendConnection.
func (r *friendConnectionResolver) User(ctx context.Context, obj *model.FriendConnection) (*model.Profile, error) {
	if obj.User == nil {
		return fallbackProfile(""), nil
	}
	return r.loadProfile(ctx, obj.User.UserID)
}

// Register is the resolver for the register field.
func (r *mutationResolver) Register(ctx context.Context, input model.RegisterInput) (*model.AuthPayload, error) {
	resp, err := r.Auth.Register(ctx, &authv1.RegisterRequest{
		Email:    input.Email,
		Username: input.Username,
		Password: input.Password,
	})
	if err != nil {
		return nil, err
	}
	return protoToModelAuthPayload(resp), nil
}

// Login is the resolver for the login field.
func (r *mutationResolver) Login(ctx context.Context, input model.LoginInput) (*model.AuthPayload, error) {
	resp, err := r.Auth.Login(ctx, &authv1.LoginRequest{
		Email:    input.Email,
		Password: input.Password,
	})
	if err != nil {
		return nil, err
	}
	return protoToModelAuthPayload(resp), nil
}

// RefreshToken is the resolver for the refreshToken field.
func (r *mutationResolver) RefreshToken(ctx context.Context, token string) (*model.AuthPayload, error) {
	resp, err := r.Auth.RefreshToken(ctx, &authv1.RefreshTokenRequest{RefreshToken: token})
	if err != nil {
		return nil, err
	}
	return protoToModelAuthPayload(resp), nil
}

// UpdateProfile is the resolver for the updateProfile field.
func (r *mutationResolver) UpdateProfile(ctx context.Context, input model.UpdateProfileInput) (*model.Profile, error) {
	me, err := requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := r.Profile.UpdateProfile(ctx, &profilev1.UpdateProfileRequest{
		UserId:      me.UserID,
		DisplayName: derefStr(input.DisplayName),
		Bio:         derefStr(input.Bio),
		AvatarKey:   derefStr(input.AvatarKey),
		AddPhotoKey: derefStr(input.AddPhotoKey),
	})
	if err != nil {
		return nil, err
	}
	return protoToModelProfile(resp.GetProfile(), false, "SELF"), nil
}

// UploadPhotoURL is the resolver for the uploadPhotoURL field.
func (r *mutationResolver) UploadPhotoURL(ctx context.Context, fileName string, contentType string, category *string) (*model.PresignedUpload, error) {
	me, err := requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	cat := "post_media"
	if category != nil && strings.TrimSpace(*category) != "" {
		cat = *category
	}
	resp, err := r.Profile.GetPresignedUploadURL(ctx, &profilev1.GetPresignedUploadURLRequest{
		UserId:      me.UserID,
		FileName:    fileName,
		ContentType: contentType,
		Category:    cat,
	})
	if err != nil {
		return nil, err
	}
	return &model.PresignedUpload{
		UploadURL:        resp.GetUploadUrl(),
		ObjectKey:        resp.GetObjectKey(),
		PublicReadURL:    resp.GetPublicReadUrl(),
		ExpiresInSeconds: int(resp.GetExpiresInSeconds()),
	}, nil
}

// CreatePost is the resolver for the createPost field.
func (r *mutationResolver) CreatePost(ctx context.Context, input model.CreatePostInput) (*model.Post, error) {
	me, err := requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := r.Feed.PostActivity(ctx, &feedv1.PostActivityRequest{
		AuthorId: me.UserID,
		Content:  input.Content,
		MediaKey: derefStr(input.MediaKey),
	})
	if err != nil {
		return nil, err
	}
	return protoToModelPost(resp.GetPost()), nil
}

// LikePost is the resolver for the likePost field.
func (r *mutationResolver) LikePost(ctx context.Context, postID string) (*model.LikeResult, error) {
	me, err := requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := r.Feed.LikePost(ctx, &feedv1.LikePostRequest{
		PostId: postID,
		UserId: me.UserID,
	})
	if err != nil {
		return nil, err
	}
	return &model.LikeResult{
		PostID:    resp.GetPostId(),
		LikeCount: int(resp.GetLikeCount()),
		Liked:     resp.GetLiked(),
	}, nil
}

// AddComment is the resolver for the addComment field.
func (r *mutationResolver) AddComment(ctx context.Context, input model.AddCommentInput) (*model.Comment, error) {
	me, err := requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := r.Feed.PostComment(ctx, &feedv1.PostCommentRequest{
		PostId:   input.PostID,
		AuthorId: me.UserID,
		ParentId: derefStr(input.ParentID),
		Content:  input.Content,
	})
	if err != nil {
		return nil, err
	}
	return protoToModelComment(resp.GetComment()), nil
}

// FollowUser is the resolver for the followUser field.
func (r *mutationResolver) FollowUser(ctx context.Context, targetUserID string) (*model.MutationStatus, error) {
	me, err := requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := r.Social.FollowUser(ctx, &socialv1.FollowUserRequest{
		ActorId:  me.UserID,
		TargetId: targetUserID,
	})
	if err != nil {
		return nil, err
	}
	return &model.MutationStatus{
		Success: resp.GetSuccess(),
		Status:  resp.GetStatus(),
	}, nil
}

// UnfollowUser is the resolver for the unfollowUser field.
func (r *mutationResolver) UnfollowUser(ctx context.Context, targetUserID string) (*model.MutationStatus, error) {
	me, err := requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := r.Social.UnfollowUser(ctx, &socialv1.UnfollowUserRequest{
		ActorId:  me.UserID,
		TargetId: targetUserID,
	})
	if err != nil {
		return nil, err
	}
	return &model.MutationStatus{
		Success: resp.GetSuccess(),
		Status:  resp.GetStatus(),
	}, nil
}

// AcceptFriendRequest is the resolver for the acceptFriendRequest field.
func (r *mutationResolver) AcceptFriendRequest(ctx context.Context, requesterID string) (*model.MutationStatus, error) {
	me, err := requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := r.Social.AcceptFriendRequest(ctx, &socialv1.AcceptFriendRequestMsg{
		ActorId:     me.UserID,
		RequesterId: requesterID,
	})
	if err != nil {
		return nil, err
	}
	return &model.MutationStatus{
		Success: resp.GetSuccess(),
		Status:  resp.GetStatus(),
	}, nil
}

// Author is the resolver for the author field on Post.
func (r *postResolver) Author(ctx context.Context, obj *model.Post) (*model.Profile, error) {
	return r.loadProfile(ctx, obj.AuthorID)
}

// Comments is the resolver for the comments field on Post.
func (r *postResolver) Comments(ctx context.Context, obj *model.Post) ([]*model.Comment, error) {
	resp, err := r.Feed.GetPostComments(ctx, &feedv1.GetPostCommentsRequest{PostId: obj.ID})
	if err != nil {
		return nil, err
	}
	out := make([]*model.Comment, 0, len(resp.GetComments()))
	for _, c := range resp.GetComments() {
		out = append(out, protoToModelComment(c))
	}
	return out, nil
}

// Me is the resolver for the me field.
func (r *queryResolver) Me(ctx context.Context) (*model.User, error) {
	id, ok := auth.IdentityFromContext(ctx)
	if !ok {
		return nil, nil
	}
	return &model.User{
		ID:       id.UserID,
		Email:    id.Email,
		Username: id.Username,
		Roles:    id.Roles,
	}, nil
}

// Profile is the resolver for the profile field.
func (r *queryResolver) Profile(ctx context.Context, userID string) (*model.Profile, error) {
	resp, err := r.Resolver.Profile.GetProfile(ctx, &profilev1.GetProfileRequest{UserId: userID})
	if err != nil {
		return nil, err
	}

	isFriend := false
	relStatus := "NONE"
	if me, ok := auth.IdentityFromContext(ctx); ok {
		if me.UserID == userID {
			relStatus = "SELF"
		} else if fr, err := r.Social.IsFriend(ctx, &socialv1.IsFriendRequest{
			UserId:   me.UserID,
			TargetId: userID,
		}); err == nil {
			isFriend = fr.GetIsFriend()
			relStatus = fr.GetStatus()
		}
	}
	return protoToModelProfile(resp.GetProfile(), isFriend, relStatus), nil
}

// Feed is the resolver for the feed field.
func (r *queryResolver) Feed(ctx context.Context, limit *int, cursor *string) (*model.FeedConnection, error) {
	me, err := requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	lim := int32(10)
	if limit != nil && *limit > 0 {
		lim = int32(*limit)
	}
	resp, err := r.Resolver.Feed.GetHomeFeed(ctx, &feedv1.GetHomeFeedRequest{
		UserId: me.UserID,
		Limit:  lim,
		Cursor: derefStr(cursor),
	})
	if err != nil {
		return nil, err
	}

	items := make([]*model.Post, 0, len(resp.GetPosts()))
	for _, p := range resp.GetPosts() {
		items = append(items, protoToModelPost(p))
	}
	var nextCursor *string
	if resp.GetNextCursor() != "" {
		nc := resp.GetNextCursor()
		nextCursor = &nc
	}
	return &model.FeedConnection{
		Items:      items,
		NextCursor: nextCursor,
		HasMore:    resp.GetHasMore(),
	}, nil
}

// FriendsList is the resolver for the friendsList field.
func (r *queryResolver) FriendsList(ctx context.Context, userID *string) ([]*model.FriendConnection, error) {
	targetID := derefStr(userID)
	if targetID == "" {
		me, err := requireAuth(ctx)
		if err != nil {
			return nil, err
		}
		targetID = me.UserID
	}

	resp, err := r.Social.GetFriends(ctx, &socialv1.GetFriendsRequest{UserId: targetID})
	if err != nil {
		return nil, err
	}
	return toFriendConnections(resp.GetEdges()), nil
}

// PendingFriendRequests is the resolver for the pendingFriendRequests field.
func (r *queryResolver) PendingFriendRequests(ctx context.Context) ([]*model.FriendConnection, error) {
	me, err := requireAuth(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := r.Social.GetPendingRequests(ctx, &socialv1.GetPendingRequestsRequest{UserId: me.UserID})
	if err != nil {
		return nil, err
	}
	return toFriendConnections(resp.GetEdges()), nil
}

// Comment returns CommentResolver implementation.
func (r *Resolver) Comment() CommentResolver { return &commentResolver{r} }

// FriendConnection returns FriendConnectionResolver implementation.
func (r *Resolver) FriendConnection() FriendConnectionResolver { return &friendConnectionResolver{r} }

// Mutation returns MutationResolver implementation.
func (r *Resolver) Mutation() MutationResolver { return &mutationResolver{r} }

// Post returns PostResolver implementation.
func (r *Resolver) Post() PostResolver { return &postResolver{r} }

// Query returns QueryResolver implementation.
func (r *Resolver) Query() QueryResolver { return &queryResolver{r} }

type commentResolver struct{ *Resolver }
type friendConnectionResolver struct{ *Resolver }
type mutationResolver struct{ *Resolver }
type postResolver struct{ *Resolver }
type queryResolver struct{ *Resolver }

func protoToModelAuthPayload(resp *authv1.AuthResponse) *model.AuthPayload {
	u := resp.GetUser()
	return &model.AuthPayload{
		AccessToken:  resp.GetAccessToken(),
		RefreshToken: resp.GetRefreshToken(),
		ExpiresIn:    int(resp.GetExpiresIn()),
		User: &model.User{
			ID:       u.GetId(),
			Email:    u.GetEmail(),
			Username: u.GetUsername(),
			Roles:    u.GetRoles(),
		},
	}
}

func protoToModelProfile(p *profilev1.Profile, isFriend bool, relStatus string) *model.Profile {
	if p == nil {
		return fallbackProfile("")
	}
	photos := p.GetPhotos()
	if photos == nil {
		photos = []string{}
	}
	return &model.Profile{
		UserID:             p.GetUserId(),
		Username:           p.GetUsername(),
		DisplayName:        p.GetDisplayName(),
		Bio:                p.GetBio(),
		AvatarURL:          p.GetAvatarUrl(),
		Photos:             photos,
		IsFriend:           isFriend,
		RelationshipStatus: relStatus,
		UpdatedAt:          p.GetUpdatedAt(),
	}
}

func fallbackProfile(userID string) *model.Profile {
	return &model.Profile{
		UserID:             userID,
		Username:           userID,
		DisplayName:        userID,
		Photos:             []string{},
		RelationshipStatus: "NONE",
	}
}

func protoToModelPost(p *feedv1.Post) *model.Post {
	var mediaURL *string
	if p.GetMediaUrl() != "" {
		m := p.GetMediaUrl()
		mediaURL = &m
	}
	return &model.Post{
		ID:           p.GetId(),
		AuthorID:     p.GetAuthorId(),
		Content:      p.GetContent(),
		MediaURL:     mediaURL,
		LikeCount:    int(p.GetLikeCount()),
		CommentCount: int(p.GetCommentCount()),
		LikedByMe:    p.GetLikedByMe(),
		CreatedAt:    p.GetCreatedAt(),
	}
}

func protoToModelComment(c *feedv1.Comment) *model.Comment {
	var parentID *string
	if c.GetParentId() != "" {
		pid := c.GetParentId()
		parentID = &pid
	}
	return &model.Comment{
		ID:        c.GetId(),
		PostID:    c.GetPostId(),
		AuthorID:  c.GetAuthorId(),
		ParentID:  parentID,
		Content:   c.GetContent(),
		CreatedAt: c.GetCreatedAt(),
	}
}

func toFriendConnections(edges []*socialv1.RelationshipEdge) []*model.FriendConnection {
	out := make([]*model.FriendConnection, 0, len(edges))
	for _, e := range edges {
		out = append(out, &model.FriendConnection{
			User:          &model.Profile{UserID: e.GetUserId()},
			Status:        e.GetStatus(),
			EstablishedAt: e.GetEstablishedAt(),
		})
	}
	return out
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
