package kubernetes

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/external-secrets/reloader/internal/events"
	corev1 "k8s.io/api/core/v1"
)

func TestStopReleasesBlockedPublisher(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		h := &Handler[*corev1.Secret]{Ctx: ctx, Cancel: cancel, EventChan: make(chan events.SecretRotationEvent, 1)}
		h.publish(events.SecretRotationEvent{SecretIdentifier: "first"})

		done := make(chan struct{})
		go func() {
			h.publish(events.SecretRotationEvent{SecretIdentifier: "second"})
			close(done)
		}()
		synctest.Wait()
		if err := h.Stop(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Error("stopped listener still waiting to publish")
		}
		if event := <-h.EventChan; event.SecretIdentifier != "first" {
			t.Fatalf("queued event = %q, want first", event.SecretIdentifier)
		}
		h.publish(events.SecretRotationEvent{SecretIdentifier: "after-stop"})
		if len(h.EventChan) != 0 {
			t.Error("stopped listener published another event")
		}
	})
}
