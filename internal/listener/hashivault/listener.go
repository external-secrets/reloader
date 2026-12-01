package hashivault

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	v1alpha1 "github.com/external-secrets/reloader/api/v1alpha1"
	"github.com/external-secrets/reloader/internal/events"
	"github.com/external-secrets/reloader/internal/listener/schema"
	"github.com/external-secrets/reloader/internal/listener/tcp"
	vault "github.com/external-secrets/reloader/pkg/models/vault"
	"github.com/go-logr/logr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// HashicorpVault represents a TCP socket listener configured to parse hashicorp vault messages.
// It utilizes a stop channel to manage its lifecycle.
type HashicorpVault struct {
	config    *v1alpha1.HashicorpVaultConfig
	context   context.Context
	cancel    context.CancelFunc
	client    client.Client
	eventChan chan events.SecretRotationEvent
	logger    logr.Logger
	tcpSocket *tcp.TCPSocket
}

func (h *HashicorpVault) processFn(message []byte) {
	msg := &vault.AuditLog{}
	err := json.Unmarshal(message, msg)
	if err != nil {
		h.logger.Error(err, "Failed to unmarshal message", "Message", message)
		return
	}
	if !vault.ValidMessage(msg) {
		h.logger.V(1).Info("Invalid message - ignoring")
		return
	}
	basePath := msg.AuthResponse.MountPoint
	// OpenBao namespaces prefix the mount_point (e.g. "prod/k8s/") while
	// request.path is namespace-relative ("k8s/data/..."), so the full
	// mount_point may not appear in the path. Match on the mount name only
	// (the last path segment) and bail out cleanly instead of panicking
	// when the path does not contain it.
	mountName := basePath
	if idx := strings.LastIndex(strings.TrimSuffix(basePath, "/"), "/"); idx >= 0 {
		mountName = basePath[idx+1:]
	}
	mountPrefix := strings.TrimSuffix(mountName, "/") + "/"
	parts := strings.SplitN(msg.AuthRequest.Path, mountPrefix, 2)
	if len(parts) < 2 {
		h.logger.V(1).Info("Path does not contain the KV mount point - ignoring", "path", msg.AuthRequest.Path, "mountPoint", basePath)
		return
	}
	// Removing "data" if any
	path := strings.TrimPrefix(parts[1], "data/")
	switch msg.AuthRequest.Operation {
	// Both a fresh create and an update to an existing key must trigger a
	// sync (an ExternalSecret may be waiting on a key that was just created).
	case "create", "update":
		h.logger.V(1).Info("Received Valid Message", "Message", msg)
		event := events.SecretRotationEvent{
			SecretIdentifier:  path,
			RotationTimestamp: time.Now().Format("2006-01-02-15-04-05.000"),
			TriggerSource:     schema.HASHICORP_VAULT,
		}
		select {
		case h.eventChan <- event:
			h.logger.V(1).Info("Published event to eventChan", "Event", event)
		case <-h.context.Done():
			h.logger.Info("Context cancelled, dropping event")
			return
		}
	default:
		h.logger.V(2).Info("Non-Applicable Operation", "Operation", msg.AuthRequest.Operation)
	}
}

// Start initiates the HashicorpVault service, making it ready to accept incoming connections.
func (h *HashicorpVault) Start() error {
	return h.tcpSocket.Start()
}

// Stop stops the HashicorpVault  by closing the stop channel.
func (h *HashicorpVault) Stop() error {
	h.cancel()
	return h.tcpSocket.Stop()
}
