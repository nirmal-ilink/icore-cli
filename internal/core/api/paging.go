package api

import (
	"context"
	"fmt"
)

// Safety limits for --all: a list that does not end (a server ignoring page numbers)
// must not loop forever or exhaust memory.
const (
	MaxItems = 1_000_000
	MaxPages = 20_000
)

// Page is one page of a list endpoint.
type Page[T any] struct {
	Items []T
	Total int
}

// Collect reads pages of size pageSize until limit items are collected (limit <= 0
// means all) or the list ends. fetch receives 1-based page numbers.
func Collect[T any](ctx context.Context, pageSize, startPage, limit int, fetch func(ctx context.Context, page, size int) (Page[T], error)) ([]T, int, error) {
	if startPage < 1 {
		startPage = 1
	}
	size := pageSize
	if limit > 0 && limit < size && startPage == 1 {
		size = limit
	}
	var out []T
	total := 0
	for page := startPage; ; page++ {
		if err := ctx.Err(); err != nil {
			return out, total, err
		}
		if page-startPage >= MaxPages || len(out) >= MaxItems {
			return out, total, fmt.Errorf("stopped after %d items: the list did not end (narrow the filters)", len(out))
		}
		p, err := fetch(ctx, page, size)
		if err != nil {
			return out, total, err
		}
		total = p.Total
		out = append(out, p.Items...)
		if limit > 0 && len(out) >= limit {
			return out[:limit], total, nil
		}
		switch {
		case len(p.Items) == 0: // an empty page always ends the list
			return out, total, nil
		case total > 0 && len(out) >= total:
			return out, total, nil
		case total == 0 && len(p.Items) < size:
			return out, total, nil
		}
	}
}

// EachPage calls emit for every page of a list, without keeping earlier pages, with
// the same end-of-list rules and safety caps as Collect. It returns the item count.
func EachPage[T any](ctx context.Context, pageSize int, fetch func(ctx context.Context, page, size int) (Page[T], error), emit func([]T) error) (int, error) {
	n := 0
	for page := 1; ; page++ {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		if page > MaxPages || n >= MaxItems {
			return n, fmt.Errorf("stopped after %d items: the list did not end (narrow the filters)", n)
		}
		p, err := fetch(ctx, page, pageSize)
		if err != nil {
			return n, err
		}
		if len(p.Items) > 0 {
			if err := emit(p.Items); err != nil {
				return n, err
			}
		}
		n += len(p.Items)
		switch {
		case len(p.Items) == 0:
			return n, nil
		case p.Total > 0 && n >= p.Total:
			return n, nil
		case p.Total == 0 && len(p.Items) < pageSize:
			return n, nil
		}
	}
}
