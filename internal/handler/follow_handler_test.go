package handler

import (
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

func TestFollowEndpointsAndConcurrency(t *testing.T) {
	env := newTestEnv()

	w1 := doReq(t, env.router, http.MethodPost, "/api/v1/auth/register",
		`{"username":"alice","email":"alice@x.com","password":"password123"}`, "")
	w2 := doReq(t, env.router, http.MethodPost, "/api/v1/auth/register",
		`{"username":"bob","email":"bob@x.com","password":"password123"}`, "")
	var alice, bob model.User
	_ = json.Unmarshal(w1.Body.Bytes(), &alice)
	_ = json.Unmarshal(w2.Body.Bytes(), &bob)

	aliceTok, _, _, _ := env.mgr.GenerateAccessToken(alice.ID, model.RoleUser)

	// Self-follow -> 400
	if w := doReq(t, env.router, http.MethodPost, "/api/v1/users/"+alice.ID+"/follow", "", aliceTok); w.Code != 400 || errorCode(t, w) != "self_follow" {
		t.Fatalf("self follow: %d %s", w.Code, w.Body)
	}

	// 50 concurrent goroutines attempting the exact same follow:
	// exactly 1 must get 201, 49 must get 409, and 0 may get 500.
	const workers = 50
	var got201, got409, got500, gotOther atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			w := doReq(t, env.router, http.MethodPost, "/api/v1/users/"+bob.ID+"/follow", "", aliceTok)
			switch w.Code {
			case http.StatusCreated:
				got201.Add(1)
			case http.StatusConflict:
				got409.Add(1)
			case http.StatusInternalServerError:
				got500.Add(1)
			default:
				gotOther.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got201.Load() != 1 || got409.Load() != workers-1 || got500.Load() != 0 || gotOther.Load() != 0 {
		t.Fatalf("concurrency mismatch: 201=%d 409=%d 500=%d other=%d",
			got201.Load(), got409.Load(), got500.Load(), gotOther.Load())
	}

	// Profile counters reflect exactly 1 follow
	wBob := doReq(t, env.router, http.MethodGet, "/api/v1/users/"+bob.ID, "", aliceTok)
	var bobProfile model.User
	_ = json.Unmarshal(wBob.Body.Bytes(), &bobProfile)
	if bobProfile.FollowerCount != 1 {
		t.Fatalf("expected bob follower_count=1, got %d", bobProfile.FollowerCount)
	}

	// Followers & following lists
	wFollowers := doReq(t, env.router, http.MethodGet, "/api/v1/users/"+bob.ID+"/followers?limit=10", "", aliceTok)
	if wFollowers.Code != 200 {
		t.Fatalf("followers: %d %s", wFollowers.Code, wFollowers.Body)
	}
	var page model.FollowPage
	_ = json.Unmarshal(wFollowers.Body.Bytes(), &page)
	if len(page.Items) != 1 || page.Items[0].ID != alice.ID || page.NextCursor != nil {
		t.Fatalf("unexpected followers page: %+v", page)
	}

	wFollowing := doReq(t, env.router, http.MethodGet, "/api/v1/users/"+alice.ID+"/following?limit=10", "", aliceTok)
	if wFollowing.Code != 200 {
		t.Fatalf("following: %d %s", wFollowing.Code, wFollowing.Body)
	}

	// Invalid cursor -> 400
	if w := doReq(t, env.router, http.MethodGet, "/api/v1/users/"+bob.ID+"/followers?cursor=bad!!!", "", aliceTok); w.Code != 400 {
		t.Fatalf("bad cursor: %d %s", w.Code, w.Body)
	}

	// Unfollow -> 204, second unfollow -> 404
	if w := doReq(t, env.router, http.MethodDelete, "/api/v1/users/"+bob.ID+"/follow", "", aliceTok); w.Code != 204 {
		t.Fatalf("unfollow: %d %s", w.Code, w.Body)
	}
	if w := doReq(t, env.router, http.MethodDelete, "/api/v1/users/"+bob.ID+"/follow", "", aliceTok); w.Code != 404 {
		t.Fatalf("unfollow again: %d", w.Code)
	}
}
