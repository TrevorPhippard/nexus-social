package dataloader

import (
	"context"
	"sync"
	"time"

	profilev1 "github.com/nexus-social/proto/gen/profile/v1"
	"google.golang.org/grpc"
)

type ctxKey string

const loaderCtxKey ctxKey = "gateway_profile_loader"

// ProfileBatchClient abstracts ProfileService.BatchGetProfiles.
type ProfileBatchClient interface {
	BatchGetProfiles(ctx context.Context, in *profilev1.BatchGetProfilesRequest, opts ...grpc.CallOption) (*profilev1.BatchGetProfilesResponse, error)
}

type pendingReq struct {
	userID string
	ch     chan result
}

type result struct {
	profile *profilev1.Profile
	err     error
}

// ProfileLoader batches and caches Profile lookups within a single GraphQL request.
type ProfileLoader struct {
	client  ProfileBatchClient
	wait    time.Duration
	maxSize int

	mu      sync.Mutex
	cache   map[string]*profilev1.Profile
	pending []*pendingReq
	timer   *time.Timer
}

// NewProfileLoader creates a request-scoped ProfileLoader.
func NewProfileLoader(client ProfileBatchClient) *ProfileLoader {
	return &ProfileLoader{
		client:  client,
		wait:    2 * time.Millisecond,
		maxSize: 100,
		cache:   make(map[string]*profilev1.Profile),
	}
}

// WithProfileLoader attaches a ProfileLoader to ctx.
func WithProfileLoader(ctx context.Context, l *ProfileLoader) context.Context {
	return context.WithValue(ctx, loaderCtxKey, l)
}

// ProfileLoaderFromContext retrieves the request-scoped ProfileLoader.
func ProfileLoaderFromContext(ctx context.Context) (*ProfileLoader, bool) {
	l, ok := ctx.Value(loaderCtxKey).(*ProfileLoader)
	return l, ok && l != nil
}

// Load fetches a profile by userID, coalescing concurrent calls in the batch window.
func (l *ProfileLoader) Load(ctx context.Context, userID string) (*profilev1.Profile, error) {
	l.mu.Lock()
	if p, ok := l.cache[userID]; ok {
		l.mu.Unlock()
		return p, nil
	}

	req := &pendingReq{
		userID: userID,
		ch:     make(chan result, 1),
	}
	l.pending = append(l.pending, req)

	if len(l.pending) >= l.maxSize {
		if l.timer != nil {
			l.timer.Stop()
			l.timer = nil
		}
		batch := l.pending
		l.pending = nil
		l.mu.Unlock()
		l.dispatch(ctx, batch)
	} else {
		if l.timer == nil {
			l.timer = time.AfterFunc(l.wait, func() {
				l.mu.Lock()
				batch := l.pending
				l.pending = nil
				l.timer = nil
				l.mu.Unlock()
				if len(batch) > 0 {
					l.dispatch(context.Background(), batch)
				}
			})
		}
		l.mu.Unlock()
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-req.ch:
		return res.profile, res.err
	}
}

func (l *ProfileLoader) dispatch(ctx context.Context, batch []*pendingReq) {
	seen := make(map[string]struct{}, len(batch))
	ids := make([]string, 0, len(batch))
	for _, req := range batch {
		if _, ok := seen[req.userID]; !ok {
			seen[req.userID] = struct{}{}
			ids = append(ids, req.userID)
		}
	}

	resp, err := l.client.BatchGetProfiles(ctx, &profilev1.BatchGetProfilesRequest{UserIds: ids})
	if err != nil {
		for _, req := range batch {
			req.ch <- result{err: err}
		}
		return
	}

	profiles := resp.GetProfiles()
	l.mu.Lock()
	for id, p := range profiles {
		l.cache[id] = p
	}
	l.mu.Unlock()

	for _, req := range batch {
		req.ch <- result{profile: profiles[req.userID]}
	}
}
