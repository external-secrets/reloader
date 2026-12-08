package pubsub

import (
	"context"
	"testing"
	"testing/synctest"

	"cloud.google.com/go/pubsub" //nolint:staticcheck
	"github.com/external-secrets/reloader/internal/events"
	"github.com/go-logr/logr"
)

func TestCancelWhileWaitingForQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		queue := make(chan events.SecretRotationEvent)
		handle := processMessage(queue, logr.Discard(), "test")
		msg := &pubsub.Message{Data: []byte(`{"protoPayload":{"methodName":"google.cloud.secretmanager.v1.SecretManagerService.AddSecretVersion","resourceName":"projects/test/secrets/key"}}`)}
		done := make(chan struct{})
		go func() {
			handle(ctx, msg)
			close(done)
		}()
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("handler returned before cancellation")
		default:
		}
		cancel()
		<-done
	})
}
