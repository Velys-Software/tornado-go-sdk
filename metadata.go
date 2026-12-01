package tornado

import (
	"context"
	"errors"
	"net/http"
)

type urlBody struct {
	URL string `json:"url"`
}

// GetMetadata reads a video's metadata without downloading it
// (POST /metadata).
func (c *Client) GetMetadata(ctx context.Context, videoURL string) (*Metadata, error) {
	if videoURL == "" {
		return nil, errors.New("tornado: URL is required")
	}
	var out Metadata
	if err := c.do(ctx, call{method: http.MethodPost, path: "/metadata", body: urlBody{videoURL}, idempotent: true}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// IsShort tells whether a YouTube URL is a Short, a regular video or a live
// stream, from its real dimensions (POST /is-short).
func (c *Client) IsShort(ctx context.Context, youtubeURL string) (*ShortInfo, error) {
	if youtubeURL == "" {
		return nil, errors.New("tornado: URL is required")
	}
	var out ShortInfo
	if err := c.do(ctx, call{method: http.MethodPost, path: "/is-short", body: urlBody{youtubeURL}, idempotent: true}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SpotifyShowHasVideo tells whether a Spotify show has at least one video
// episode (GET /spotify/show/{id}/hasVideo). showID is the base62 ID from
// the show URL. A lookup not served from cache is billed.
func (c *Client) SpotifyShowHasVideo(ctx context.Context, showID string) (*SpotifyShowVideo, error) {
	id, err := escapeID("show", showID)
	if err != nil {
		return nil, err
	}
	var out SpotifyShowVideo
	if err := c.do(ctx, call{method: http.MethodGet, path: "/spotify/show/" + id + "/hasVideo", idempotent: true}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetUsage returns usage counters and limits of the API key (GET /usage).
func (c *Client) GetUsage(ctx context.Context) (*Usage, error) {
	var out Usage
	if err := c.do(ctx, call{method: http.MethodGet, path: "/usage", idempotent: true}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
