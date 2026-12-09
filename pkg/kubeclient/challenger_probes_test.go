package kubeclient

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
)

func TestChallenger_ConfigMapAndSecretBinaryPreservation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	origBin := []byte{0x00, 0x01, 0x89, 0x50, 0x4e, 0x47, 0xff}
	origText := "hello-world"
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "cm-bin", Namespace: "default", ResourceVersion: "1"},
		Data:       map[string]string{"cfg.txt": origText},
		BinaryData: map[string][]byte{"logo.png": origBin},
	}
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "sec-bin", Namespace: "default", ResourceVersion: "1"},
		Type:       corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"token":    []byte("super-secret-token"),
			"cert.der": origBin,
		},
	}
	client := fake.NewClientset(cm, sec)

	// 1. UpdateConfigMapData with nil BinaryData preserves cm.BinaryData
	cmRes, err := UpdateConfigMapData(ctx, client, "default", "cm-bin", map[string]string{"cfg.txt": "updated"}, nil)
	if err != nil {
		t.Fatalf("UpdateConfigMapData(nil binaryData) failed: %v", err)
	}
	if cmRes.BinaryData["logo.png"] != base64.StdEncoding.EncodeToString(origBin) {
		t.Fatalf("expected ConfigMap binaryData preserved when nil passed, got %+v", cmRes.BinaryData)
	}

	// 2. UpdateConfigMapData with invalid base64 fails without mutating
	if _, err := UpdateConfigMapData(ctx, client, "default", "cm-bin", map[string]string{"cfg.txt": "x"}, map[string]string{"logo.png": "!!!not-base64!!!"}); !errors.Is(err, ErrInvalidYAMLPayload) {
		t.Fatalf("expected ErrInvalidYAMLPayload on invalid base64, got %v", err)
	}
	storedCM, _ := client.CoreV1().ConfigMaps("default").Get(ctx, "cm-bin", metav1.GetOptions{})
	if storedCM.Data["cfg.txt"] != "updated" || !bytes.Equal(storedCM.BinaryData["logo.png"], origBin) {
		t.Fatalf("invalid base64 mutated ConfigMap unexpectedly: data=%+v bin=%+v", storedCM.Data, storedCM.BinaryData)
	}

	// 3. UpdateSecretData with <binary N bytes> sentinel and __REDACTED__ never zeroes binary data
	if _, err := UpdateSecretData(ctx, client, "default", "sec-bin", map[string]string{
		"token":    secretRedactedValue,
		"cert.der": "<binary 7 bytes>",
	}); err != nil {
		t.Fatalf("UpdateSecretData failed: %v", err)
	}
	storedSec, _ := client.CoreV1().Secrets("default").Get(ctx, "sec-bin", metav1.GetOptions{})
	if string(storedSec.Data["token"]) != "super-secret-token" {
		t.Fatalf("expected __REDACTED__ to preserve token, got %q", storedSec.Data["token"])
	}
	if !bytes.Equal(storedSec.Data["cert.der"], origBin) {
		t.Fatalf("expected <binary 7 bytes> sentinel to preserve binary bytes, got %x", storedSec.Data["cert.der"])
	}
}

func TestChallenger_HelmDecodeErrorsMultiRevRollbackAnd404(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	// 1. Corrupt base64 / corrupt gzip / invalid json / empty payloads
	for name, payload := range map[string][]byte{
		"empty":        {},
		"bad-base64":   []byte("!!!not-base64!!!"),
		"corrupt-gzip": []byte(base64.StdEncoding.EncodeToString([]byte{0x1f, 0x8b, 0x08, 0x00, 0xff, 0xff})),
		"bad-json":     []byte(base64.StdEncoding.EncodeToString([]byte("{not-json"))),
	} {
		if _, err := decodeHelmReleasePayload(payload); err == nil {
			t.Fatalf("decodeHelmReleasePayload(%s) unexpectedly succeeded", name)
		}
	}

	// 2. Corrupt secret in cluster is skipped safely; querying missing/corrupt-only release returns 404
	corruptSec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "sh.helm.release.v1.corrupt-rel.v1",
			Namespace: "default",
			Labels:    map[string]string{"owner": "helm", "name": "corrupt-rel", "version": "1"},
		},
		Type: helmReleaseSecretType,
		Data: map[string][]byte{"release": []byte("!!!corrupt-base64!!!")},
	}
	corruptGzipSec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "sh.helm.release.v1.corrupt-gz.v1",
			Namespace: "default",
			Labels:    map[string]string{"owner": "helm", "name": "corrupt-gz", "version": "1"},
		},
		Type: helmReleaseSecretType,
		Data: map[string][]byte{"release": []byte(base64.StdEncoding.EncodeToString([]byte{0x1f, 0x8b, 0x00, 0x01}))},
	}

	// Multi-revision release: v1 -> v2 -> v3
	makeRelSecret := func(ver int, mode, status string) *corev1.Secret {
		rel := helmRawRelease{
			Name:      "app",
			Namespace: "default",
			Version:   ver,
			Manifest:  "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: app-cfg\n  namespace: default\ndata:\n  ver: " + mode + "\n",
			Info:      &helmRawInfo{FirstDeployed: time.Now(), LastDeployed: time.Now(), Status: status},
			Chart:     &helmRawChart{Metadata: &helmRawChartMeta{Name: "app", Version: "1.0." + mode}},
		}
		return &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "sh.helm.release.v1.app.v" + mode,
				Namespace: "default",
				Labels:    map[string]string{"owner": "helm", "name": "app", "version": mode, "status": status},
			},
			Type: helmReleaseSecretType,
			Data: map[string][]byte{"release": buildHelmTestFixture(t, rel)},
		}
	}

	client := fake.NewClientset(
		corruptSec,
		corruptGzipSec,
		makeRelSecret(1, "1", "superseded"),
		makeRelSecret(2, "2", "superseded"),
		makeRelSecret(3, "3", "deployed"),
	)

	// Listing works despite corrupt secrets
	rels, err := ListHelmReleases(ctx, client, "default")
	if err != nil || len(rels) != 1 || rels[0].Revision != 3 {
		t.Fatalf("expected 1 healthy release at rev 3, got %+v err=%v", rels, err)
	}

	// Missing release -> 404 NotFound
	for _, fnName := range []string{"get", "history", "rollback", "uninstall"} {
		switch fnName {
		case "get":
			_, err = GetHelmRelease(ctx, client, "default", "missing-rel")
		case "history":
			_, err = GetHelmReleaseHistory(ctx, client, "default", "missing-rel")
		case "rollback":
			_, err = RollbackHelmRelease(ctx, client, nil, nil, "default", "missing-rel", 1)
		case "uninstall":
			err = UninstallHelmRelease(ctx, client, nil, nil, "default", "missing-rel")
		}
		if !apierrors.IsNotFound(err) {
			t.Fatalf("%s missing release: expected IsNotFound, got %v", fnName, err)
		}
	}
	// Corrupt-only release also yields NotFound
	if _, err := GetHelmRelease(ctx, client, "default", "corrupt-rel"); !apierrors.IsNotFound(err) {
		t.Fatalf("expected NotFound for corrupt-only release, got %v", err)
	}

	// Multi-revision rollback: targetRevision=0 rolls back v3 -> v2 creating v4; then targetRevision=1 rolls back v4 -> v1 creating v5
	scheme := runtime.NewScheme()
	cmGVR := schema.GroupVersionResource{Group: "", Version: "v1", Resource: "configmaps"}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{cmGVR: "ConfigMapList"})
	mapper := apimeta.NewDefaultRESTMapper([]schema.GroupVersion{{Group: "", Version: "v1"}})
	mapper.Add(schema.GroupVersionKind{Group: "", Version: "v1", Kind: "ConfigMap"}, apimeta.RESTScopeNamespace)

	v4, err := RollbackHelmRelease(ctx, client, dyn, mapper, "default", "app", 0)
	if err != nil || v4.Revision != 4 || !strings.Contains(v4.Description, "Rollback to 2") {
		t.Fatalf("rollback to previous (0) failed: %+v err=%v", v4, err)
	}
	v5, err := RollbackHelmRelease(ctx, client, dyn, mapper, "default", "app", 1)
	if err != nil || v5.Revision != 5 || !strings.Contains(v5.Description, "Rollback to 1") {
		t.Fatalf("rollback to rev 1 failed: %+v err=%v", v5, err)
	}
	if _, err := RollbackHelmRelease(ctx, client, dyn, mapper, "default", "app", 99); !errors.Is(err, ErrHelmRevisionNotFound) {
		t.Fatalf("expected ErrHelmRevisionNotFound for rev 99, got %v", err)
	}
}

func TestChallenger_CronParserEdgeCases(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 12, 9, 15, 30, 0, 0, time.UTC) // 23:30 in Asia/Shanghai

	// Invalid cron expressions
	for _, expr := range []string{
		"", "   ", "* * *", "* * * * * *", "60 * * * *", "* 24 * * *",
		"* * 0 * *", "* * 32 * *", "* * * 13 *", "* * * * 8", "* * * * foo",
		"*/0 * * * *", "5-2 * * * *", "1,,2 * * * *", "TZ=Asia/Shanghai", "0 0 31 2 *",
	} {
		if got := nextCronTime(expr, "", false, base); got != nil {
			t.Fatalf("expected nil for invalid/impossible cron %q, got %v", expr, *got)
		}
	}

	// Suspended CronJob always returns nil
	if got := nextCronTime("@daily", "Asia/Shanghai", true, base); got != nil {
		t.Fatalf("expected nil for suspended CronJob, got %v", *got)
	}

	// @daily in Asia/Shanghai at 23:30 CST (15:30 UTC) -> next midnight CST = 16:00 UTC same day
	got := nextCronTime("@daily", "Asia/Shanghai", false, base)
	want := time.Date(2026, 12, 9, 16, 0, 0, 0, time.UTC)
	if got == nil || !got.Equal(want) {
		t.Fatalf("@daily Asia/Shanghai: got %v, want %v", got, want)
	}

	// Invalid timezone returns nil
	if got := nextCronTime("@daily", "Mars/Olympus_Mons", false, base); got != nil {
		t.Fatalf("expected nil for invalid timezone, got %v", *got)
	}
}

func TestChallenger_PodFilePathSecurity(t *testing.T) {
	t.Parallel()

	// Traversal resolves safely inside root, control chars rejected, shell quoting escapes payloads
	for _, bad := range []string{"/tmp/a\x00b", "/tmp/a\nb", "/tmp/a\rb"} {
		if _, err := cleanPosixPath(bad); err == nil {
			t.Fatalf("expected control char path %q to be rejected", bad)
		}
	}
	if got, err := cleanPosixPath("/var/log/../../etc/passwd"); err != nil || got != "/etc/passwd" {
		t.Fatalf("unexpected cleaned traversal: (%q, %v)", got, err)
	}
	if got, err := cleanPosixPath("/tmp/../../"); err != nil || got != "/" {
		t.Fatalf("expected traversal to root to return '/', got (%q, %v)", got, err)
	}

	payload := "/tmp/'; rm -rf / #"
	q := shellQuote(payload)
	if q != "'/tmp/'\\''; rm -rf / #'" {
		t.Fatalf("unexpected shellQuote output: %s", q)
	}
}
