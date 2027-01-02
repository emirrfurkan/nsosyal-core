package model

// TrendingTag represents a hashtag and its occurrence count within a time window.
type TrendingTag struct {
	Tag   string `json:"tag"`
	Count int64  `json:"count"`
}

// TrendingResponse is returned by GET /api/v1/trending.
type TrendingResponse struct {
	Window string        `json:"window"`
	Items  []TrendingTag `json:"items"`
}
