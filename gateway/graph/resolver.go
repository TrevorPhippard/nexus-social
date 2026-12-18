package graph

import (
	"log/slog"

	authv1 "github.com/nexus-social/proto/gen/auth/v1"
	feedv1 "github.com/nexus-social/proto/gen/feed/v1"
	profilev1 "github.com/nexus-social/proto/gen/profile/v1"
	socialv1 "github.com/nexus-social/proto/gen/social/v1"
)

// Resolver holds downstream gRPC service clients for GraphQL resolvers.
type Resolver struct {
	Auth    authv1.AuthServiceClient
	Profile profilev1.ProfileServiceClient
	Social  socialv1.SocialServiceClient
	Feed    feedv1.FeedServiceClient
	Logger  *slog.Logger
}
