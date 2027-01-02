package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/couchbase/gocb/v2"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// fixedUTCLayout produces fixed-width 27-char UTC timestamps so SQL++ string
// comparisons and B-tree index ordering match exact chronological order.
const fixedUTCLayout = "2006-01-02T15:04:05.000000Z"

type cbPostDoc struct {
	ID        string   `json:"id"`
	AuthorID  string   `json:"authorId"`
	Text      string   `json:"text"`
	Hashtags  []string `json:"hashtags"`
	CreatedAt string   `json:"createdAt"`
}

func toCBPost(p model.Post) cbPostDoc {
	tags := p.Hashtags
	if tags == nil {
		tags = []string{}
	}
	return cbPostDoc{
		ID:        p.ID,
		AuthorID:  p.AuthorID,
		Text:      p.Text,
		Hashtags:  tags,
		CreatedAt: p.CreatedAt.UTC().Format(fixedUTCLayout),
	}
}

func (d cbPostDoc) toModel() (model.Post, error) {
	t, err := time.Parse(time.RFC3339Nano, d.CreatedAt)
	if err != nil {
		return model.Post{}, fmt.Errorf("parse post createdAt %q: %w", d.CreatedAt, err)
	}
	tags := d.Hashtags
	if tags == nil {
		tags = []string{}
	}
	return model.Post{
		ID:        d.ID,
		AuthorID:  d.AuthorID,
		Text:      d.Text,
		Hashtags:  tags,
		CreatedAt: t.UTC(),
	}, nil
}

type cbCommentDoc struct {
	ID        string  `json:"id"`
	PostID    string  `json:"postId"`
	AuthorID  string  `json:"authorId"`
	ParentID  *string `json:"parentId"`
	Text      string  `json:"text"`
	CreatedAt string  `json:"createdAt"`
}

func toCBComment(c model.Comment) cbCommentDoc {
	return cbCommentDoc{
		ID:        c.ID,
		PostID:    c.PostID,
		AuthorID:  c.AuthorID,
		ParentID:  c.ParentID,
		Text:      c.Text,
		CreatedAt: c.CreatedAt.UTC().Format(fixedUTCLayout),
	}
}

func (d cbCommentDoc) toModel() (model.Comment, error) {
	t, err := time.Parse(time.RFC3339Nano, d.CreatedAt)
	if err != nil {
		return model.Comment{}, fmt.Errorf("parse comment createdAt %q: %w", d.CreatedAt, err)
	}
	return model.Comment{
		ID:        d.ID,
		PostID:    d.PostID,
		AuthorID:  d.AuthorID,
		ParentID:  d.ParentID,
		Text:      d.Text,
		CreatedAt: t.UTC(),
	}, nil
}

// CouchbasePostRepository stores posts in `<bucket>.<scope>.posts`.
type CouchbasePostRepository struct {
	scope *gocb.Scope
	coll  *gocb.Collection
}

func NewCouchbasePostRepository(store *CouchbaseStore) *CouchbasePostRepository {
	scope := store.Scope()
	return &CouchbasePostRepository{
		scope: scope,
		coll:  scope.Collection("posts"),
	}
}

func (r *CouchbasePostRepository) Create(ctx context.Context, post model.Post) (*model.Post, error) {
	doc := toCBPost(post)
	if _, err := r.coll.Insert(model.PostDocKey(post.ID), doc, &gocb.InsertOptions{Context: ctx}); err != nil {
		if errors.Is(err, gocb.ErrDocumentExists) {
			return nil, &model.ConflictError{Field: "post"}
		}
		return nil, fmt.Errorf("couchbase insert post: %w", err)
	}
	out, err := doc.toModel()
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (r *CouchbasePostRepository) GetByID(ctx context.Context, id string) (*model.Post, error) {
	res, err := r.coll.Get(model.PostDocKey(id), &gocb.GetOptions{Context: ctx})
	if err != nil {
		if errors.Is(err, gocb.ErrDocumentNotFound) {
			return nil, model.ErrNotFound
		}
		return nil, fmt.Errorf("couchbase get post: %w", err)
	}
	var doc cbPostDoc
	if err := res.Content(&doc); err != nil {
		return nil, fmt.Errorf("decode post: %w", err)
	}
	out, err := doc.toModel()
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// GetByIDs fetches multiple posts via KV bulk-get, preserving input order and skipping deleted docs.
func (r *CouchbasePostRepository) GetByIDs(ctx context.Context, ids []string) ([]model.Post, error) {
	if len(ids) == 0 {
		return []model.Post{}, nil
	}
	ops := make([]gocb.BulkOp, len(ids))
	for i, id := range ids {
		ops[i] = &gocb.GetOp{ID: model.PostDocKey(id)}
	}
	if err := r.coll.Do(ops, &gocb.BulkOpOptions{Context: ctx}); err != nil {
		return nil, fmt.Errorf("couchbase bulk get posts: %w", err)
	}

	posts := make([]model.Post, 0, len(ids))
	for _, op := range ops {
		getOp := op.(*gocb.GetOp)
		if getOp.Err != nil {
			if errors.Is(getOp.Err, gocb.ErrDocumentNotFound) {
				continue
			}
			return nil, fmt.Errorf("couchbase bulk get item %s: %w", getOp.ID, getOp.Err)
		}
		var doc cbPostDoc
		if err := getOp.Result.Content(&doc); err != nil {
			return nil, fmt.Errorf("decode bulk post: %w", err)
		}
		p, err := doc.toModel()
		if err != nil {
			return nil, err
		}
		posts = append(posts, p)
	}
	return posts, nil
}

func (r *CouchbasePostRepository) Delete(ctx context.Context, id string) error {
	if _, err := r.coll.Remove(model.PostDocKey(id), &gocb.RemoveOptions{Context: ctx}); err != nil {
		if errors.Is(err, gocb.ErrDocumentNotFound) {
			return model.ErrNotFound
		}
		return fmt.Errorf("couchbase remove post: %w", err)
	}
	return nil
}

func (r *CouchbasePostRepository) ListByAuthor(ctx context.Context, authorID string, limit int, cursor *model.FollowCursor) ([]model.Post, *model.FollowCursor, error) {
	fetch := limit + 1
	params := map[string]any{
		"authorId": authorID,
		"limit":    fetch,
	}

	stmt := `
		SELECT p.id, p.authorId, p.text, p.hashtags, p.createdAt
		  FROM posts p
		 WHERE p.authorId = $authorId
		 ORDER BY p.createdAt DESC, p.id DESC
		 LIMIT $limit`
	if cursor != nil {
		stmt = `
			SELECT p.id, p.authorId, p.text, p.hashtags, p.createdAt
			  FROM posts p
			 WHERE p.authorId = $authorId
			   AND (p.createdAt < $cursorTime OR (p.createdAt = $cursorTime AND p.id < $cursorId))
			 ORDER BY p.createdAt DESC, p.id DESC
			 LIMIT $limit`
		params["cursorTime"] = cursor.CreatedAt.UTC().Format(fixedUTCLayout)
		params["cursorId"] = cursor.UserID
	}

	res, err := r.scope.Query(stmt, &gocb.QueryOptions{
		NamedParameters: params,
		ScanConsistency: gocb.QueryScanConsistencyRequestPlus,
		Context:         ctx,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("couchbase list posts: %w", err)
	}
	defer func() { _ = res.Close() }()

	posts := make([]model.Post, 0, limit)
	hasMore := false
	for res.Next() {
		var doc cbPostDoc
		if err := res.Row(&doc); err != nil {
			return nil, nil, fmt.Errorf("scan post row: %w", err)
		}
		if len(posts) == limit {
			hasMore = true
			break
		}
		p, err := doc.toModel()
		if err != nil {
			return nil, nil, err
		}
		posts = append(posts, p)
	}
	if err := res.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate posts: %w", err)
	}

	var next *model.FollowCursor
	if hasMore && len(posts) > 0 {
		last := posts[len(posts)-1]
		next = &model.FollowCursor{CreatedAt: last.CreatedAt, UserID: last.ID}
	}
	return posts, next, nil
}

// CouchbaseCommentRepository stores comments in `<bucket>.<scope>.comments`.
type CouchbaseCommentRepository struct {
	scope *gocb.Scope
	coll  *gocb.Collection
}

func NewCouchbaseCommentRepository(store *CouchbaseStore) *CouchbaseCommentRepository {
	scope := store.Scope()
	return &CouchbaseCommentRepository{
		scope: scope,
		coll:  scope.Collection("comments"),
	}
}

func (r *CouchbaseCommentRepository) Create(ctx context.Context, comment model.Comment) (*model.Comment, error) {
	doc := toCBComment(comment)
	if _, err := r.coll.Insert(model.CommentDocKey(comment.ID), doc, &gocb.InsertOptions{Context: ctx}); err != nil {
		if errors.Is(err, gocb.ErrDocumentExists) {
			return nil, &model.ConflictError{Field: "comment"}
		}
		return nil, fmt.Errorf("couchbase insert comment: %w", err)
	}
	out, err := doc.toModel()
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (r *CouchbaseCommentRepository) GetByID(ctx context.Context, id string) (*model.Comment, error) {
	res, err := r.coll.Get(model.CommentDocKey(id), &gocb.GetOptions{Context: ctx})
	if err != nil {
		if errors.Is(err, gocb.ErrDocumentNotFound) {
			return nil, model.ErrNotFound
		}
		return nil, fmt.Errorf("couchbase get comment: %w", err)
	}
	var doc cbCommentDoc
	if err := res.Content(&doc); err != nil {
		return nil, fmt.Errorf("decode comment: %w", err)
	}
	out, err := doc.toModel()
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (r *CouchbaseCommentRepository) ListByPost(ctx context.Context, postID string, limit int, cursor *model.FollowCursor) ([]model.Comment, *model.FollowCursor, error) {
	fetch := limit + 1
	params := map[string]any{
		"postId": postID,
		"limit":  fetch,
	}

	stmt := `
		SELECT c.id, c.postId, c.authorId, c.parentId, c.text, c.createdAt
		  FROM comments c
		 WHERE c.postId = $postId
		 ORDER BY c.createdAt ASC, c.id ASC
		 LIMIT $limit`
	if cursor != nil {
		stmt = `
			SELECT c.id, c.postId, c.authorId, c.parentId, c.text, c.createdAt
			  FROM comments c
			 WHERE c.postId = $postId
			   AND (c.createdAt > $cursorTime OR (c.createdAt = $cursorTime AND c.id > $cursorId))
			 ORDER BY c.createdAt ASC, c.id ASC
			 LIMIT $limit`
		params["cursorTime"] = cursor.CreatedAt.UTC().Format(fixedUTCLayout)
		params["cursorId"] = cursor.UserID
	}

	res, err := r.scope.Query(stmt, &gocb.QueryOptions{
		NamedParameters: params,
		ScanConsistency: gocb.QueryScanConsistencyRequestPlus,
		Context:         ctx,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("couchbase list comments: %w", err)
	}
	defer func() { _ = res.Close() }()

	comments := make([]model.Comment, 0, limit)
	hasMore := false
	for res.Next() {
		var doc cbCommentDoc
		if err := res.Row(&doc); err != nil {
			return nil, nil, fmt.Errorf("scan comment row: %w", err)
		}
		if len(comments) == limit {
			hasMore = true
			break
		}
		cm, err := doc.toModel()
		if err != nil {
			return nil, nil, err
		}
		comments = append(comments, cm)
	}
	if err := res.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate comments: %w", err)
	}

	var next *model.FollowCursor
	if hasMore && len(comments) > 0 {
		last := comments[len(comments)-1]
		next = &model.FollowCursor{CreatedAt: last.CreatedAt, UserID: last.ID}
	}
	return comments, next, nil
}
