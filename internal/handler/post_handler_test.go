package handler

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

func TestPostAndCommentEndpoints(t *testing.T) {
	env := newTestEnv()

	w1 := doReq(t, env.router, http.MethodPost, "/api/v1/auth/register",
		`{"username":"alice","email":"alice@x.com","password":"password123"}`, "")
	w2 := doReq(t, env.router, http.MethodPost, "/api/v1/auth/register",
		`{"username":"bob","email":"bob@x.com","password":"password123"}`, "")
	var alice, bob model.User
	_ = json.Unmarshal(w1.Body.Bytes(), &alice)
	_ = json.Unmarshal(w2.Body.Bytes(), &bob)

	aliceTok, _, _, _ := env.mgr.GenerateAccessToken(alice.ID, model.RoleUser)
	bobTok, _, _, _ := env.mgr.GenerateAccessToken(bob.ID, model.RoleUser)

	// Unauthenticated create -> 401
	if w := doReq(t, env.router, http.MethodPost, "/api/v1/posts", `{"text":"hi"}`, ""); w.Code != 401 {
		t.Fatalf("unauth create post: %d", w.Code)
	}

	// Over 280 chars -> 422
	longText := `{"text":"` + strings.Repeat("a", 281) + `"}`
	if w := doReq(t, env.router, http.MethodPost, "/api/v1/posts", longText, aliceTok); w.Code != 422 {
		t.Fatalf("too long post: %d %s", w.Code, w.Body)
	}

	// Create post -> 201 with hashtags
	wPost := doReq(t, env.router, http.MethodPost, "/api/v1/posts", `{"text":"Merhaba #Go #Couchbase #go"}`, aliceTok)
	if wPost.Code != 201 {
		t.Fatalf("create post: %d %s", wPost.Code, wPost.Body)
	}
	var post model.Post
	_ = json.Unmarshal(wPost.Body.Bytes(), &post)
	if post.AuthorID != alice.ID || len(post.Hashtags) != 2 {
		t.Fatalf("unexpected post: %+v", post)
	}

	// Get post -> 200
	if w := doReq(t, env.router, http.MethodGet, "/api/v1/posts/"+post.ID, "", bobTok); w.Code != 200 {
		t.Fatalf("get post: %d %s", w.Code, w.Body)
	}

	// List user posts -> 200
	wList := doReq(t, env.router, http.MethodGet, "/api/v1/users/"+alice.ID+"/posts?limit=10", "", bobTok)
	if wList.Code != 200 {
		t.Fatalf("list user posts: %d %s", wList.Code, wList.Body)
	}
	var postPage model.PostPage
	_ = json.Unmarshal(wList.Body.Bytes(), &postPage)
	if len(postPage.Items) != 1 || postPage.Items[0].ID != post.ID {
		t.Fatalf("unexpected user posts page: %+v", postPage)
	}

	// Create comment + reply -> 201
	wC1 := doReq(t, env.router, http.MethodPost, "/api/v1/posts/"+post.ID+"/comments", `{"text":"İlk yorum"}`, bobTok)
	if wC1.Code != 201 {
		t.Fatalf("create comment: %d %s", wC1.Code, wC1.Body)
	}
	var c1 model.Comment
	_ = json.Unmarshal(wC1.Body.Bytes(), &c1)

	wC2 := doReq(t, env.router, http.MethodPost, "/api/v1/posts/"+post.ID+"/comments",
		`{"text":"Yanıt","parentId":"`+c1.ID+`"}`, aliceTok)
	if wC2.Code != 201 {
		t.Fatalf("create reply: %d %s", wC2.Code, wC2.Body)
	}

	// List comments -> 200 with 2 items
	wCL := doReq(t, env.router, http.MethodGet, "/api/v1/posts/"+post.ID+"/comments?limit=10", "", bobTok)
	if wCL.Code != 200 {
		t.Fatalf("list comments: %d %s", wCL.Code, wCL.Body)
	}
	var cPage model.CommentPage
	_ = json.Unmarshal(wCL.Body.Bytes(), &cPage)
	if len(cPage.Items) != 2 {
		t.Fatalf("expected 2 comments, got %d", len(cPage.Items))
	}

	// Ownership check: bob cannot delete alice's post -> 403
	if w := doReq(t, env.router, http.MethodDelete, "/api/v1/posts/"+post.ID, "", bobTok); w.Code != 403 || errorCode(t, w) != "forbidden" {
		t.Fatalf("bob delete alice post: %d %s", w.Code, w.Body)
	}
	// Owner deletes -> 204, then GET -> 404
	if w := doReq(t, env.router, http.MethodDelete, "/api/v1/posts/"+post.ID, "", aliceTok); w.Code != 204 {
		t.Fatalf("alice delete post: %d %s", w.Code, w.Body)
	}
	if w := doReq(t, env.router, http.MethodGet, "/api/v1/posts/"+post.ID, "", aliceTok); w.Code != 404 {
		t.Fatalf("get deleted post: %d", w.Code)
	}
}
