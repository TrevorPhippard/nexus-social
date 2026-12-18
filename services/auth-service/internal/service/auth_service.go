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
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexus-social/pkg/events"
	authv1 "github.com/nexus-social/proto/gen/auth/v1"
	"github.com/nexus-social/services/auth-service/internal/db"
	"github.com/nexus-social/services/auth-service/internal/jwt"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Store abstracts transactional and non-transactional persistence for AuthService.
type Store interface {
	db.Querier
	WithinTx(ctx context.Context, fn func(q db.Querier) error) error
}

// PGStore implements Store backed by a pgxpool.Pool.
type PGStore struct {
	*db.Queries
	pool *pgxpool.Pool
}

// NewPGStore creates a PGStore using the given connection pool.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{
		Queries: db.New(pool),
		pool:    pool,
	}
}

// WithinTx executes fn inside a PostgreSQL transaction.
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

// AuthService implements authv1.AuthServiceServer.
type AuthService struct {
	authv1.UnimplementedAuthServiceServer
	store  Store
	jwtMgr *jwt.Manager
	logger *slog.Logger
}

// NewAuthService constructs a new AuthService.
func NewAuthService(store Store, jwtMgr *jwt.Manager, logger *slog.Logger) *AuthService {
	return &AuthService{
		store:  store,
		jwtMgr: jwtMgr,
		logger: logger,
	}
}

func (s *AuthService) Register(ctx context.Context, req *authv1.RegisterRequest) (*authv1.AuthResponse, error) {
	email := strings.TrimSpace(strings.ToLower(req.GetEmail()))
	username := strings.TrimSpace(req.GetUsername())
	password := req.GetPassword()

	if email == "" || !strings.Contains(email, "@") {
		return nil, status.Error(codes.InvalidArgument, "valid email is required")
	}
	if len(username) < 2 || len(username) > 64 {
		return nil, status.Error(codes.InvalidArgument, "username must be between 2 and 64 characters")
	}
	if len(password) < 6 {
		return nil, status.Error(codes.InvalidArgument, "password must be at least 6 characters")
	}

	hashBytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		s.logger.Error("failed to hash password", "error", err)
		return nil, status.Error(codes.Internal, "failed to process password")
	}

	rawRefresh, refreshHash, refreshExp, err := s.jwtMgr.GenerateRefreshToken()
	if err != nil {
		s.logger.Error("failed to generate refresh token", "error", err)
		return nil, status.Error(codes.Internal, "failed to generate refresh token")
	}

	var createdUser db.User
	err = s.store.WithinTx(ctx, func(q db.Querier) error {
		u, err := q.CreateUser(ctx, db.CreateUserParams{
			Email:        email,
			Username:     username,
			PasswordHash: string(hashBytes),
			Roles:        []string{"USER"},
		})
		if err != nil {
			return err
		}
		createdUser = u

		if _, err := q.InsertRefreshToken(ctx, db.InsertRefreshTokenParams{
			UserID:    u.ID,
			TokenHash: refreshHash,
			ExpiresAt: pgtype.Timestamptz{Time: refreshExp, Valid: true},
		}); err != nil {
			return err
		}

		userIDStr := uuidString(u.ID)
		cePayload, err := events.NewCloudEvent(
			uuid.NewString(),
			"auth-service",
			"user.created",
			userIDStr,
			events.UserCreatedData{
				UserID:   userIDStr,
				Email:    u.Email,
				Username: u.Username,
			},
		)
		if err != nil {
			return fmt.Errorf("marshal user.created event: %w", err)
		}

		if _, err := q.InsertOutboxEvent(ctx, db.InsertOutboxEventParams{
			AggregateType: "user",
			AggregateID:   userIDStr,
			EventType:     "user.created",
			Topic:         "user.created",
			Payload:       cePayload,
		}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, status.Error(codes.AlreadyExists, "email or username already exists")
		}
		s.logger.Error("register transaction failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to register user")
	}

	return s.buildAuthResponse(createdUser, rawRefresh)
}

func (s *AuthService) Login(ctx context.Context, req *authv1.LoginRequest) (*authv1.AuthResponse, error) {
	email := strings.TrimSpace(strings.ToLower(req.GetEmail()))
	password := req.GetPassword()
	if email == "" || password == "" {
		return nil, status.Error(codes.InvalidArgument, "email and password are required")
	}

	user, err := s.store.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.Unauthenticated, "invalid credentials")
		}
		s.logger.Error("get user by email failed", "error", err)
		return nil, status.Error(codes.Internal, "authentication failed")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid credentials")
	}

	rawRefresh, refreshHash, refreshExp, err := s.jwtMgr.GenerateRefreshToken()
	if err != nil {
		s.logger.Error("failed to generate refresh token", "error", err)
		return nil, status.Error(codes.Internal, "failed to generate refresh token")
	}

	if _, err := s.store.InsertRefreshToken(ctx, db.InsertRefreshTokenParams{
		UserID:    user.ID,
		TokenHash: refreshHash,
		ExpiresAt: pgtype.Timestamptz{Time: refreshExp, Valid: true},
	}); err != nil {
		s.logger.Error("insert refresh token failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to persist refresh token")
	}

	return s.buildAuthResponse(user, rawRefresh)
}

func (s *AuthService) VerifyToken(_ context.Context, req *authv1.VerifyTokenRequest) (*authv1.VerifyTokenResponse, error) {
	token := strings.TrimSpace(req.GetAccessToken())
	if token == "" {
		return &authv1.VerifyTokenResponse{Valid: false}, nil
	}

	claims, err := s.jwtMgr.VerifyAccessToken(token)
	if err != nil {
		return &authv1.VerifyTokenResponse{Valid: false}, nil
	}

	return &authv1.VerifyTokenResponse{
		Valid: true,
		User: &authv1.UserIdentity{
			Id:       claims.UserID,
			Email:    claims.Email,
			Username: claims.Username,
			Roles:    claims.Roles,
		},
	}, nil
}

func (s *AuthService) RefreshToken(ctx context.Context, req *authv1.RefreshTokenRequest) (*authv1.AuthResponse, error) {
	rawToken := strings.TrimSpace(req.GetRefreshToken())
	if rawToken == "" {
		return nil, status.Error(codes.InvalidArgument, "refresh_token is required")
	}

	tokenHash := jwt.HashToken(rawToken)
	newRawRefresh, newRefreshHash, newRefreshExp, err := s.jwtMgr.GenerateRefreshToken()
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to generate refresh token")
	}

	var user db.User
	err = s.store.WithinTx(ctx, func(q db.Querier) error {
		rt, err := q.GetRefreshTokenByHash(ctx, tokenHash)
		if err != nil {
			return err
		}
		if rt.Revoked || !rt.ExpiresAt.Valid || rt.ExpiresAt.Time.Before(time.Now().UTC()) {
			return errInvalidRefreshToken
		}
		if err := q.RevokeRefreshToken(ctx, rt.ID); err != nil {
			return err
		}
		u, err := q.GetUserByID(ctx, rt.UserID)
		if err != nil {
			return err
		}
		user = u

		if _, err := q.InsertRefreshToken(ctx, db.InsertRefreshTokenParams{
			UserID:    u.ID,
			TokenHash: newRefreshHash,
			ExpiresAt: pgtype.Timestamptz{Time: newRefreshExp, Valid: true},
		}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errInvalidRefreshToken) {
			return nil, status.Error(codes.Unauthenticated, "invalid or expired refresh token")
		}
		s.logger.Error("refresh token transaction failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to refresh token")
	}

	return s.buildAuthResponse(user, newRawRefresh)
}

var errInvalidRefreshToken = errors.New("invalid or expired refresh token")

func (s *AuthService) buildAuthResponse(u db.User, rawRefresh string) (*authv1.AuthResponse, error) {
	userIDStr := uuidString(u.ID)
	accessToken, expiresIn, err := s.jwtMgr.GenerateAccessToken(userIDStr, u.Email, u.Username, u.Roles)
	if err != nil {
		s.logger.Error("generate access token failed", "error", err)
		return nil, status.Error(codes.Internal, "failed to generate access token")
	}

	return &authv1.AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: rawRefresh,
		ExpiresIn:    expiresIn,
		User: &authv1.UserIdentity{
			Id:       userIDStr,
			Email:    u.Email,
			Username: u.Username,
			Roles:    u.Roles,
		},
	}, nil
}

func uuidString(u pgtype.UUID) string {
	if !u.Valid {
		return ""
	}
	parsed, err := uuid.FromBytes(u.Bytes[:])
	if err != nil {
		return ""
	}
	return parsed.String()
}
