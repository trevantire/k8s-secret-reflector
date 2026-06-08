package controllers

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

// MirrorLogic handles the core mirroring operations for secrets.
// This is extracted for testability and reuse.
type MirrorLogic struct {
	client.Client
}

// MirrorSpec describes a desired mirror relationship.
type MirrorSpec struct {
	SourceName      string
	SourceNamespace string
	TargetNamespace string
}

// SyncMirror ensures the target secret matches the source.
// Returns true if an update was made.
func (m *MirrorLogic) SyncMirror(ctx context.Context, spec MirrorSpec) (bool, error) {
	logger := log.FromContext(ctx)

	// Fetch source
	var source corev1.Secret
	sourceKey := types.NamespacedName{
		Namespace: spec.SourceNamespace,
		Name:      spec.SourceName,
	}
	if err := m.Get(ctx, sourceKey, &source); err != nil {
		return false, fmt.Errorf("fetching source secret %s/%s: %w", spec.SourceNamespace, spec.SourceName, err)
	}

	// Fetch or detect target
	targetKey := types.NamespacedName{
		Namespace: spec.TargetNamespace,
		Name:      spec.SourceName,
	}
	var target corev1.Secret
	err := m.Get(ctx, targetKey, &target)

	if errors.IsNotFound(err) {
		// Create
		newMirror := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      spec.SourceName,
				Namespace: spec.TargetNamespace,
				Labels:    buildMirrorLabels(source.Labels),
				Annotations: map[string]string{
					"secret-reflector/source-namespace": spec.SourceNamespace,
					"secret-reflector/source-name":      spec.SourceName,
				},
			},
			Data:       copyData(source.Data),
			StringData: copyStringData(source.StringData),
			Type:       source.Type,
		}
		if createErr := m.Create(ctx, newMirror); createErr != nil {
			return false, fmt.Errorf("creating mirror: %w", createErr)
		}
		logger.Info("created mirror secret", "name", spec.SourceName, "namespace", spec.TargetNamespace)
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("fetching target secret: %w", err)
	}

	// Check if update needed
	if !mirrorNeedsUpdate(&source, &target) {
		return false, nil
	}

	// Update
	target.Data = copyData(source.Data)
	target.StringData = copyStringData(source.StringData)
	target.Labels = buildMirrorLabels(source.Labels)
	target.Type = source.Type

	if updateErr := m.Update(ctx, &target); updateErr != nil {
		return false, fmt.Errorf("updating mirror: %w", updateErr)
	}
	logger.Info("updated mirror secret", "name", spec.SourceName, "namespace", spec.TargetNamespace)
	return true, nil
}

// DeleteMirror removes a mirrored secret.
func (m *MirrorLogic) DeleteMirror(ctx context.Context, name, namespace string) error {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
	}
	err := m.Delete(ctx, secret)
	if err != nil && !errors.IsNotFound(err) {
		return fmt.Errorf("deleting mirror %s/%s: %w", namespace, name, err)
	}
	return nil
}

// ListReflected returns all reflected secrets in a namespace.
func (m *MirrorLogic) ListReflected(ctx context.Context, namespace string) ([]corev1.Secret, error) {
	var secretList corev1.SecretList
	if err := m.List(ctx, &secretList,
		client.InNamespace(namespace),
		client.MatchingLabels{ReflectedLabel: "true"},
	); err != nil {
		return nil, fmt.Errorf("listing reflected secrets in %s: %w", namespace, err)
	}
	return secretList.Items, nil
}

// mirrorNeedsUpdate checks if the target needs to be synced.
func mirrorNeedsUpdate(source, target *corev1.Secret) bool {
	if source.Type != target.Type {
		return true
	}
	if len(source.Data) != len(target.Data) {
		return true
	}
	for k, v := range source.Data {
		tv, ok := target.Data[k]
		if !ok || string(tv) != string(v) {
			return true
		}
	}
	return false
}

func copyData(src map[string][]byte) map[string][]byte {
	if src == nil {
		return nil
	}
	dst := make(map[string][]byte, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func copyStringData(src map[string]string) map[string]string {
	if src == nil {
		return nil
	}
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
