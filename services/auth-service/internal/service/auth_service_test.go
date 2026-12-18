package service

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	authv1 "github.com/nexus-social/proto/gen/auth/v1"
	"github.com/nexus-social/services/auth-service/internal/db"
	"github.com/nexus-social/services/auth-service/internal/jwt"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type memAuthStore struct {
	users         map[string]db.User
	byEmail       map[string]string
	refreshTokens map[string]db.RefreshToken
	outbox        []db.InsertOutboxEventParams
}

func newMemAuthStore() *memAuthStore {
	return &memAuthStore{
		users:         make(map[string]db.User),
		byEmail:       make(map[string]string),
		refreshTokens: make(map[string]db.RefreshToken),
	}
}

func (m *memAuthStore) WithinTx(_ context.Context, fn func(q db.Querier) error) error {
	return fn(m)
}

func (m *memAuthStore) CreateUser(_ context.Context, arg db.CreateUserParams) (db.User, error) {
	if _, exists := m.byEmail[arg.Email]; exists {
		return db.User{}, &pgconn.PgError{Code: "23505"}
	}
	id := uuid.New()
	u := db.User{
		ID:           pgtype.UUID{Bytes: id, Valid: true},
		Email:        arg.Email,
		Username:     arg.Username,
		PasswordHash: arg.PasswordHash,
		Roles:        arg.Roles,
		CreatedAt:    pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	m.users[id.String()] = u
	m.byEmail[arg.Email] = id.String()
	return u, nil
}

func (m *memAuthStore) GetUserByEmail(_ context.Context, email string) (db.User, error) {
	id, ok := m.byEmail[email]
	if !ok {
		return db.User{}, pgx.ErrNoRows
	}
	return m.users[id], nil
}

func (m *memAuthStore) GetUserByID(_ context.Context, id pgtype.UUID) (db.User, error) {
	u, ok := m.users[uuidString(id)]
	if !ok {
		return db.User{}, pgx.ErrNoRows
	}
	return u, nil
}

func (m *memAuthStore) InsertRefreshToken(_ context.Context, arg db.InsertRefreshTokenParams) (db.RefreshToken, error) {
	rt := db.RefreshToken{
		ID:        pgtype.UUID{Bytes: uuid.New(), Valid: true},
		UserID:    arg.UserID,
		TokenHash: arg.TokenHash,
		ExpiresAt: arg.ExpiresAt,
		Revoked:   false,
		CreatedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	m.refreshTokens[arg.TokenHash] = rt
	return rt, nil
}

func (m *memAuthStore) GetRefreshTokenByHash(_ context.Context, tokenHash string) (db.RefreshToken, error) {
	rt, ok := m.refreshTokens[tokenHash]
	if !ok {
		return db.RefreshToken{}, pgx.ErrNoRows
	}
	return rt, nil
}

func (m *memAuthStore) RevokeRefreshToken(_ context.Context, id pgtype.UUID) error {
	for k, rt := range m.refreshTokens {
		if rt.ID == id {
			rt.Revoked = true
			m.refreshTokens[k] = rt
			return nil
		}
	}
	return nil
}

func (m *memAuthStore) InsertOutboxEvent(_ context.Context, arg db.InsertOutboxEventParams) (db.InsertOutboxEventRow, error) {
	m.outbox = append(m.outbox, arg)
	return db.InsertOutboxEventRow{
		ID:        pgtype.UUID{Bytes: uuid.New(), Valid: true},
		CreatedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}, nil
}

func TestJWTManagerSignVerifyAndRefreshTokenHashing(t *testing.T) {
	mgr, err := jwt.NewManager("test-secret-key-at-least-32-chars-long", "nexus-auth-test", 5*time.Minute, 24*time.Hour)
	require.NoError(t, err)

	token, ttl, err := mgr.GenerateAccessToken("user-123", "ada@nexus.dev", "ada", []string{"USER"})
	require.NoError(t, err)
	require.Equal(t, int64(300), ttl)
	require.NotEmpty(t, token)

	claims, err := mgr.VerifyAccessToken(token)
	require.NoError(t, err)
	require.Equal(t, "user-123", claims.UserID)

	rawRefresh, hash, exp, err := mgr.GenerateRefreshToken()
	require.NoError(t, err)
	require.Equal(t, jwt.HashToken(rawRefresh), hash)
	require.True(t, exp.After(time.Now()))
}

func TestAuthServiceLifecycle(t *testing.T) {
	store := newMemAuthStore()
	mgr, err := jwt.NewManager("test-secret-key-at-least-32-chars-long", "nexus-auth-test", 15*time.Minute, 24*time.Hour)
	require.NoError(t, err)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewAuthService(store, mgr, logger)

	ctx := context.Background()

	// Register
	regResp, err := svc.Register(ctx, &authv1.RegisterRequest{
		Email:    "Ada@Nexus.dev",
		Username: "ada_lovelace",
		Password: "Password123!",
	})
	require.NoError(t, err)
	require.NotEmpty(t, regResp.GetAccessToken())
	require.NotEmpty(t, regResp.GetRefreshToken())
	require.Equal(t, "ada@nexus.dev", regResp.GetUser().GetEmail())
	require.Len(t, store.outbox, 1)
	require.Equal(t, "user.created", store.outbox[0].Topic)

	// Duplicate register fails with AlreadyExists
	_, err = svc.Register(ctx, &authv1.RegisterRequest{
		Email:    "ada@nexus.dev",
		Username: "ada2",
		Password: "Password123!",
	})
	require.Equal(t, codes.AlreadyExists, status.Code(err))

	// VerifyToken
	verResp, err := svc.VerifyToken(ctx, &authv1.VerifyTokenRequest{AccessToken: regResp.GetAccessToken()})
	require.NoError(t, err)
	require.True(t, verResp.GetValid())
	require.Equal(t, regResp.GetUser().GetId(), verResp.GetUser().GetId())

	// Login
	loginResp, err := svc.Login(ctx, &authv1.LoginRequest{
		Email:    "ada@nexus.dev",
		Password: "Password123!",
	})
	require.NoError(t, err)
	require.NotEmpty(t, loginResp.GetAccessToken())

	// Wrong password
	_, err = svc.Login(ctx, &authv1.LoginRequest{
		Email:    "ada@nexus.dev",
		Password: "wrong",
	})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	// RefreshToken rotates token and revokes old one
	refResp, err := svc.RefreshToken(ctx, &authv1.RefreshTokenRequest{RefreshToken: loginResp.GetRefreshToken()})
	require.NoError(t, err)
	require.NotEqual(t, loginResp.GetRefreshToken(), refResp.GetRefreshToken())

	// Reusing revoked refresh token fails
	_, err = svc.RefreshToken(ctx, &authv1.RefreshTokenRequest{RefreshToken: loginResp.GetRefreshToken()})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
}
