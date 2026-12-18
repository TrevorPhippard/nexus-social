package grpcutil

import (
	"context"
	"strings"

	"google.golang.org/grpc/metadata"
)

const (
	HeaderUserID = "x-user-id"
	HeaderRoles  = "x-roles"
)

type ctxKey string

const (
	userIDKey ctxKey = "grpc_user_id"
	rolesKey  ctxKey = "grpc_roles"
)

func InjectOutgoingUserContext(ctx context.Context, userID string, roles []string) context.Context {
	md, ok := metadata.FromOutgoingContext(ctx)
	if !ok {
		md = metadata.New(nil)
	} else {
		md = md.Copy()
	}
	if userID != "" {
		md.Set(HeaderUserID, userID)
	}
	if len(roles) > 0 {
		md.Set(HeaderRoles, strings.Join(roles, ","))
	}
	return metadata.NewOutgoingContext(ctx, md)
}

func ExtractIncomingToContext(ctx context.Context) context.Context {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ctx
	}
	if vals := md.Get(HeaderUserID); len(vals) > 0 && vals[0] != "" {
		ctx = context.WithValue(ctx, userIDKey, vals[0])
	}
	if vals := md.Get(HeaderRoles); len(vals) > 0 && vals[0] != "" {
		parts := strings.Split(vals[0], ",")
		var roles []string
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed != "" {
				roles = append(roles, trimmed)
			}
		}
		ctx = context.WithValue(ctx, rolesKey, roles)
	}
	return ctx
}

func UserIDFromContext(ctx context.Context) string {
	v, _ := ctx.Value(userIDKey).(string)
	return v
}

func RolesFromContext(ctx context.Context) []string {
	v, _ := ctx.Value(rolesKey).([]string)
	return v
}
