package hashivault

import (
	"context"
	"testing"
	"time"

	"github.com/external-secrets/reloader/internal/events"
	"github.com/go-logr/logr"
)

// auditEntry builds a minimal audit log line for a KV write, as produced by
// Vault/OpenBao socket audit devices. With Vault/OpenBao namespaces enabled,
// response.mount_point is namespace-prefixed (e.g. "prod/k8s/") while
// request.path is namespace-relative ("k8s/data/...").
func auditEntry(namespace, mountPoint, path, operation string) string {
	s := `{"type":"response","request":{"path":"` + path + `","operation":"` + operation + `"},"response":{"mount_point":"` + mountPoint + `","mount_type":"kv"}}`
	if namespace != "" {
		s = `{"type":"response","request":{"path":"` + path + `","operation":"` + operation + `"},"response":{"mount_point":"` + mountPoint + `","mount_type":"kv"},"namespace":{"id":"` + namespace + `"}}`
	}
	return s
}

func newTestHashicorpVault(t *testing.T) (*HashicorpVault, chan events.SecretRotationEvent) {
	t.Helper()
	eventChan := make(chan events.SecretRotationEvent, 1)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h := &HashicorpVault{
		config:    nil,
		context:   ctx,
		cancel:    cancel,
		eventChan: eventChan,
		logger:    logr.Discard(),
	}
	return h, eventChan
}

func TestProcessFn_NamespacedMountPoint(t *testing.T) {
	h, eventChan := newTestHashicorpVault(t)

	// Namespaced OpenBao: mount_point is namespace-prefixed, path is relative.
	// This used to panic with index-out-of-range before the fix.
	h.processFn([]byte(auditEntry("prod", "prod/k8s/", "k8s/data/s3/my-secret", "update")))

	select {
	case ev := <-eventChan:
		if ev.SecretIdentifier != "s3/my-secret" {
			t.Errorf("expected identifier %q, got %q", "s3/my-secret", ev.SecretIdentifier)
		}
	case <-time.After(time.Second):
		t.Fatal("expected a rotation event, got none")
	}
}

func TestProcessFn_RootMountPoint(t *testing.T) {
	h, eventChan := newTestHashicorpVault(t)

	h.processFn([]byte(auditEntry("", "k8s/", "k8s/data/foo", "create")))

	select {
	case ev := <-eventChan:
		if ev.SecretIdentifier != "foo" {
			t.Errorf("expected identifier %q, got %q", "foo", ev.SecretIdentifier)
		}
	case <-time.After(time.Second):
		t.Fatal("expected a rotation event, got none")
	}
}

func TestProcessFn_PathDoesNotContainMountPoint(t *testing.T) {
	h, eventChan := newTestHashicorpVault(t)

	// Must not panic and must not emit an event.
	h.processFn([]byte(auditEntry("prod", "prod/k8s/", "other/mount/data/x", "update")))

	select {
	case ev := <-eventChan:
		t.Errorf("expected no event, got %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestProcessFn_ReadOperationsAreIgnored(t *testing.T) {
	h, eventChan := newTestHashicorpVault(t)

	h.processFn([]byte(auditEntry("", "k8s/", "k8s/data/foo", "read")))
	h.processFn([]byte(auditEntry("", "k8s/", "k8s/data/foo", "list")))

	select {
	case ev := <-eventChan:
		t.Errorf("expected no event, got %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
}
