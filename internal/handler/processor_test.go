package handler

import (
	"context"
	"slices"
	"testing"

	esv1 "github.com/external-secrets/external-secrets/apis/externalsecrets/v1"
	"github.com/external-secrets/reloader/api/v1alpha1"
	"github.com/external-secrets/reloader/internal/events"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestRotationUsesCurrentDestinationSelector(t *testing.T) {
	ctx := t.Context()
	scheme := runtime.NewScheme()
	if err := esv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	for _, name := range []string{"blue", "green"} {
		es := &esv1.ExternalSecret{
			ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: name, Labels: map[string]string{"team": name}},
			Spec: esv1.ExternalSecretSpec{Data: []esv1.ExternalSecretData{{
				RemoteRef: esv1.ExternalSecretDataRemoteRef{Key: "shared-key"},
			}}},
		}
		if err := c.Create(ctx, es); err != nil {
			t.Fatal(err)
		}
	}
	var apiSelectors []string
	apiReader := interceptor.NewClient(c, interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			apiSelectors = append(apiSelectors, (&client.ListOptions{}).ApplyOptions(opts).AsListOptions().LabelSelector)
			return c.List(ctx, list, opts...)
		},
	})
	h := NewEventHandler(c, apiReader)
	invalid := v1alpha1.DestinationToWatch{Type: "ExternalSecret", ExternalSecret: &v1alpha1.ExternalSecretDestination{
		LabelSelectors: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
			{Key: "team", Operator: metav1.LabelSelectorOpIn},
		}},
	}}
	for _, tc := range []struct{ team, key, timestamp, wantBlue, wantGreen string }{
		{"blue", "unrelated", "first", "", ""},
		{"blue", "shared-key", "second", "second", ""},
		{"green", "shared-key", "third", "second", "third"},
		{"", "shared-key", "fourth", "fourth", "fourth"},
	} {
		valid := v1alpha1.DestinationToWatch{Type: "ExternalSecret", ExternalSecret: &v1alpha1.ExternalSecretDestination{}}
		if tc.team != "" {
			valid.ExternalSecret.LabelSelectors = &metav1.LabelSelector{MatchLabels: map[string]string{"team": tc.team}}
		}
		h.UpdateDestinationsToWatch([]v1alpha1.DestinationToWatch{invalid, valid})
		event := events.SecretRotationEvent{SecretIdentifier: tc.key, RotationTimestamp: tc.timestamp}
		if err := h.HandleEvent(ctx, event); err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]string{"blue": tc.wantBlue, "green": tc.wantGreen} {
			var es esv1.ExternalSecret
			if err := c.Get(ctx, client.ObjectKey{Namespace: "default", Name: name}, &es); err != nil {
				t.Fatal(err)
			}
			if got := es.Annotations["reloader/last-rotated"]; got != want {
				t.Errorf("after %s event, %s last-rotated = %q, want %q", tc.timestamp, name, got, want)
			}
		}
	}
	if want := []string{"team=blue", "team=blue", "team=green"}; !slices.Equal(apiSelectors, want) {
		t.Errorf("selectors sent to API reader = %v, want %v", apiSelectors, want)
	}
}
