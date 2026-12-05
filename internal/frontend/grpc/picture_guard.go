package grpc

import "context"

type pictureGuardKey struct{}

// WithPictureGuard confines the picture files the calls made with the returned context read:
// guard refuses a file before a rendering, a document's diagram or a diagram import opens it.
func WithPictureGuard(ctx context.Context, guard func(path string) error) context.Context {
	return context.WithValue(ctx, pictureGuardKey{}, guard)
}

// pictureGuardOf is the guard WithPictureGuard set on ctx, nil when none was.
func pictureGuardOf(ctx context.Context) func(path string) error {
	guard, _ := ctx.Value(pictureGuardKey{}).(func(path string) error)
	return guard
}
