package assistant

import "context"

type snapshotRemoteKey struct{}
type snapshotDeviceKey struct{}

func WithSnapshotRemote(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, snapshotRemoteKey{}, ip)
}

func WithSnapshotDevice(ctx context.Context, device string) context.Context {
	return context.WithValue(ctx, snapshotDeviceKey{}, device)
}

func SnapshotSpeaker(ctx context.Context) (device, remote string) {
	device, _ = ctx.Value(snapshotDeviceKey{}).(string)
	remote, _ = ctx.Value(snapshotRemoteKey{}).(string)
	return
}
