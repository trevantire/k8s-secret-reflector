package controllers

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

const (
	// ReflectAnnotation is the annotation key that triggers reflection.
	// Value should be a comma-separated list of target namespaces.
	ReflectAnnotation = "secret-reflector/reflect-to"

	// ReflectedLabel marks a secret as a reflected copy.
	ReflectedLabel = "secret-reflector/reflected"

	// FinalizerName for cleanup on deletion.
	FinalizerName = "secret-reflector/finalizer"
)

// SecretReflectorReconciler reconciles Secrets with the reflect annotation.
type SecretReflectorReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	Log    log.Logger
}

// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update;patch;delete

// Reconcile watches Secrets and reflects them to target namespaces.
func (r *SecretReflectorReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	// Fetch the source secret
	var secret corev1.Secret
	if err := r.Get(ctx, req.NamespacedName, &secret); err != nil {
		if errors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Check for reflect annotation
	targetNS, ok := secret.Annotations[ReflectAnnotation]
	if !ok {
		return ctrl.Result{}, nil
	}

	logger.Info("reflecting secret", "secret", req.NamespacedName, "targets", targetNS)

	// Parse target namespaces
	namespaces := parseNamespaces(targetNS)

	// Handle deletion: remove finalizer after cleaning up reflected copies
	if !secret.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(&secret, FinalizerName) {
			if err := r.cleanupReflected(ctx, &secret, namespaces); err != nil {
				return ctrl.Result{}, err
			}
			controllerutil.RemoveFinalizer(&secret, FinalizerName)
			if err := r.Update(ctx, &secret); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	// Add finalizer if not present
	if !controllerutil.ContainsFinalizer(&secret, FinalizerName) {
		controllerutil.AddFinalizer(&secret, FinalizerName)
		if err := r.Update(ctx, &secret); err != nil {
			return ctrl.Result{}, err
		}
	}

	// Reflect to each target namespace
	for _, ns := range namespaces {
		if ns == req.Namespace {
			continue // skip source namespace
		}
		if err := r.ensureMirror(ctx, &secret, ns); err != nil {
			logger.Error(err, "failed to mirror secret", "target", ns)
			return ctrl.Result{RequeueAfter: 10 * time.Second}, err
		}
	}

	return ctrl.Result{}, nil
}

// ensureMirror creates or updates the mirrored secret in the target namespace.
func (r *SecretReflectorReconciler) ensureMirror(ctx context.Context, source *corev1.Secret, targetNS string) error {
	mirrorKey := types.NamespacedName{
		Namespace: targetNS,
		Name:      source.Name,
	}

	var existing corev1.Secret
	err := r.Get(ctx, mirrorKey, &existing)

	if errors.IsNotFound(err) {
		// Create new mirror
		mirror := buildMirror(source, targetNS)
		if err := r.Create(ctx, mirror); err != nil {
			return fmt.Errorf("creating mirror in %s: %w", targetNS, err)
		}
		return nil
	}
	if err != nil {
		return err
	}

	// Update existing mirror
	existing.Data = source.Data
	existing.StringData = source.StringData
	existing.Labels = buildMirrorLabels(source.Labels)
	if err := r.Update(ctx, &existing); err != nil {
		return fmt.Errorf("updating mirror in %s: %w", targetNS, err)
	}

	return nil
}

// cleanupReflected deletes all reflected copies of the secret.
func (r *SecretReflectorReconciler) cleanupReflected(ctx context.Context, source *corev1.Secret, namespaces []string) error {
	for _, ns := range namespaces {
		if ns == source.Namespace {
			continue
		}
		mirror := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      source.Name,
				Namespace: ns,
			},
		}
		if err := r.Delete(ctx, mirror); err != nil && !errors.IsNotFound(err) {
			return fmt.Errorf("deleting mirror in %s: %w", ns, err)
		}
	}
	return nil
}

// SetupWithManager registers the controller with the manager.
func (r *SecretReflectorReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&corev1.Secret{}).
		Complete(r)
}

func buildMirror(source *corev1.Secret, targetNS string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      source.Name,
			Namespace: targetNS,
			Labels:    buildMirrorLabels(source.Labels),
			Annotations: map[string]string{
				"secret-reflector/source-namespace": source.Namespace,
				"secret-reflector/source-name":      source.Name,
			},
		},
		Data:       source.Data,
		StringData: source.StringData,
		Type:       source.Type,
	}
}

func buildMirrorLabels(sourceLabels map[string]string) map[string]string {
	labels := make(map[string]string, len(sourceLabels)+1)
	for k, v := range sourceLabels {
		labels[k] = v
	}
	labels[ReflectedLabel] = "true"
	return labels
}

func parseNamespaces(raw string) []string {
	var result []string
	current := ""
	for _, c := range raw {
		if c == ',' {
			if current != "" {
				result = append(result, current)
				current = ""
			}
		} else if c != ' ' {
			current += string(c)
		}
	}
	if current != "" {
		result = append(result, current)
	}
	return result
}
