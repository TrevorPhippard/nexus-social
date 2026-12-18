package dataloader

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	profilev1 "github.com/nexus-social/proto/gen/profile/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type fakeBatchProfileClient struct {
	calls atomic.Int32
}

func (f *fakeBatchProfileClient) BatchGetProfiles(_ context.Context, in *profilev1.BatchGetProfilesRequest, _ ...grpc.CallOption) (*profilev1.BatchGetProfilesResponse, error) {
	f.calls.Add(1)
	out := make(map[string]*profilev1.Profile, len(in.GetUserIds()))
	for _, id := range in.GetUserIds() {
		out[id] = &profilev1.Profile{
			UserId:      id,
			Username:    "user-" + id,
			DisplayName: "User " + id,
		}
	}
	return &profilev1.BatchGetProfilesResponse{Profiles: out}, nil
}

func TestProfileLoaderBatchesConcurrentRequests(t *testing.T) {
	client := &fakeBatchProfileClient{}
	loader := NewProfileLoader(client)

	ctx := context.Background()
	ids := []string{"u1", "u2", "u3", "u1"}

	var wg sync.WaitGroup
	results := make([]*profilev1.Profile, len(ids))
	for i, id := range ids {
		wg.Add(1)
		go func(idx int, uid string) {
			defer wg.Done()
			p, err := loader.Load(ctx, uid)
			require.NoError(t, err)
			results[idx] = p
		}(i, id)
	}
	wg.Wait()

	require.Equal(t, int32(1), client.calls.Load())
	require.Equal(t, "user-u1", results[0].GetUsername())
	require.Equal(t, "user-u2", results[1].GetUsername())
	require.Equal(t, "user-u3", results[2].GetUsername())
	require.Equal(t, "user-u1", results[3].GetUsername())
}
