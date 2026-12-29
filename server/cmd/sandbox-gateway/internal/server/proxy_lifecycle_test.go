package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
	ktesting "k8s.io/client-go/testing"
	extfake "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned/fake"
	sandboxv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/biz"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/service"
	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway/v1"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

func TestColdWakeOnFirstRequest(t *testing.T) {
	for _, entry := range []string{"proxy health", "create home snapshot"} {
		t.Run(entry, func(t *testing.T) {
			const (
				archive     = "saved workspace and home"
				homeArchive = "home after restoring workspace"
				template    = "default"
				warmPool    = "test-pool"
				namespace   = "sandbox-test"
			)
			var restored atomic.Bool
			runtimeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/state/save":
					writeRuntimeArchive(w, archive)
				case "/v1/state/restore":
					data, err := io.ReadAll(r.Body)
					if err != nil || string(data) != archive {
						http.Error(w, "unexpected cold archive", http.StatusBadRequest)
						return
					}
					restored.Store(true)
					_, _ = io.WriteString(w, "{\"entries\":1,\"bytes_written\":24}")
				case "/healthz", "/v1/snapshot/save":
					if !restored.Load() {
						http.Error(w, "runtime has not restored its state", http.StatusConflict)
						return
					}
					if r.URL.Path == "/healthz" {
						_, _ = io.WriteString(w, "running")
					} else {
						writeRuntimeArchive(w, homeArchive)
					}
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(runtimeServer.Close)
			addr := runtimeServer.Listener.Addr().(*net.TCPAddr)

			redis := miniredis.RunT(t)
			client := goredis.NewClient(&goredis.Options{Addr: redis.Addr()})
			t.Cleanup(func() { _ = client.Close() })
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			tracker := biz.NewInactivityTracker(client, time.Minute, logger)
			cfg := &conf.Server{SandboxGateway: &conf.Server_SandboxGateway{
				Namespace: namespace, DefaultTemplate: template, WarmPoolName: warmPool, InnerApiSecretKey: testSecretKey,
				SandboxReadyTimeout: durationpb.New(3 * time.Second),
				Provision:           &conf.Server_SandboxProvision{SandboxTtl: durationpb.New(time.Hour)},
				Runtime:             &conf.Server_Runtime{Port: int32(addr.Port), AuthToken: "runtime-token"},
				WorkspaceCold: &conf.Server_WorkspaceCold{
					Enabled: proto.Bool(true), MaxSizeBytes: proto.Int64(1 << 20),
					Timeout: durationpb.New(3 * time.Second), MaxConcurrent: proto.Int32(1),
					Oss: &conf.Server_WorkspaceColdOSS{
						KeyPrefix: proto.String("cold/"),
					},
				},
				HomeSnapshot: &conf.Server_HomeSnapshot{
					Enabled: proto.Bool(true), KeyPrefix: "home/", SnapshotTimeout: durationpb.New(3 * time.Second),
					Storage: &common.ObjectStorage{Type: "local", Local: &common.ObjectStorage_Local{Path: t.TempDir()}},
				},
			}}
			ext := readyClaimClient(t, addr.IP.String())
			kube := sandboxResourceServer(t, namespace, warmPool, template)
			cold, err := biz.NewColdStore(cfg, logger, biz.NewColdStorageLoader())
			require.NoError(t, err)
			runtimeClient := biz.NewSandboxRuntimeClient(cfg)
			uc, cleanup, err := biz.NewSandboxUsecase(
				cfg, &rest.Config{Host: kube.URL, Timeout: 4 * time.Second}, ext, biz.NewTemplateResolver(cfg),
				tracker, redisutil.NewDifyRedis(client), runtimeClient, cold, logger,
			)
			require.NoError(t, err)
			t.Cleanup(cleanup)

			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
			require.NoError(t, err)
			redis.FastForward(2 * time.Minute)
			require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))
			claims, err := ext.ExtensionsV1beta1().SandboxClaims(namespace).List(ctx, metav1.ListOptions{})
			require.NoError(t, err)
			require.Empty(t, claims.Items)
			require.Eventually(t, func() bool {
				sandbox, err := uc.GetSandbox(ctx, info.ID)
				return err == nil && sandbox.Status == biz.StatusSuspended
			}, time.Second, 10*time.Millisecond)

			if entry == "proxy health" {
				req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/proxy/healthz", nil)
				req.Header.Set(proxyHeaderInnerAPIKey, testSecretKey)
				req.Header.Set(headerSandboxID, info.ID)
				w := httptest.NewRecorder()
				NewProxyRouter(uc, cfg, logger).ServeHTTP(w, req)
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
				require.Equal(t, "running", w.Body.String())
			} else {
				store := biz.NewSnapshotStore(cfg, logger)
				require.NotNil(t, store)
				snapshots := biz.NewHomeSnapshotUsecase(cfg, store, runtimeClient, uc, logger)
				svc := service.NewSandboxService(uc, snapshots, logger)
				reply, err := svc.CreateHomeSnapshot(ctx, &v1.CreateHomeSnapshotRequest{
					SandboxId: info.ID, TenantId: "tenant", AgentId: "agent", HomeSnapshotId: "snapshot",
				})
				require.NoError(t, err)
				require.Equal(t, "tenant/agent/snapshot", reply.GetSnapshotRef())
				saved, err := store.Load("home/" + reply.GetSnapshotRef() + "/home.tar.zst")
				require.NoError(t, err)
				require.Equal(t, homeArchive, string(saved))
			}
			require.True(t, restored.Load())
			require.Eventually(t, func() bool {
				sandbox, err := uc.GetSandbox(ctx, info.ID)
				return err == nil && sandbox.ID == info.ID && sandbox.Status == biz.StatusRunning
			}, time.Second, 10*time.Millisecond)
		})
	}
}

func writeRuntimeArchive(w http.ResponseWriter, archive string) {
	w.Header().Set("Trailer", "X-Snapshot-Status, X-Snapshot-Sha256")
	_, _ = io.WriteString(w, archive)
	digest := sha256.Sum256([]byte(archive))
	w.Header().Set("X-Snapshot-Status", "ok")
	w.Header().Set("X-Snapshot-Sha256", hex.EncodeToString(digest[:]))
}

func readyClaimClient(t *testing.T, ip string) *extfake.Clientset {
	t.Helper()
	client := extfake.NewSimpleClientset() //nolint:staticcheck // This generated client has no NewClientset.
	var created int
	client.PrependReactor("create", "sandboxclaims", func(action ktesting.Action) (bool, runtime.Object, error) {
		claim := action.(ktesting.CreateAction).GetObject().(*sandboxv1beta1.SandboxClaim)
		created++
		claim.Name = fmt.Sprintf("%s%d", claim.GenerateName, created)
		claim.UID = types.UID(claim.Name)
		claim.ResourceVersion = "1"
		claim.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionTrue}}
		claim.Status.SandboxStatus.PodIPs = []string{ip}
		return false, nil, nil
	})
	return client
}

func sandboxResourceServer(t *testing.T, namespace, warmPool, template string) *httptest.Server {
	t.Helper()
	version := sandboxv1beta1.GroupVersion.String()
	pool := &sandboxv1beta1.SandboxWarmPool{
		TypeMeta:   metav1.TypeMeta{APIVersion: version, Kind: "SandboxWarmPool"},
		ObjectMeta: metav1.ObjectMeta{Name: warmPool, Namespace: namespace, ResourceVersion: "1"},
	}
	pool.Spec.TemplateRef.Name = template
	resources := map[string]runtime.Object{
		"sandboxwarmpools": pool,
		"sandboxtemplates": &sandboxv1beta1.SandboxTemplate{
			TypeMeta:   metav1.TypeMeta{APIVersion: version, Kind: "SandboxTemplate"},
			ObjectMeta: metav1.ObjectMeta{Name: template, Namespace: namespace, ResourceVersion: "1"},
		},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		object := resources[path.Base(r.URL.Path)]
		if object == nil {
			http.NotFound(w, r)
			return
		}
		kind := object.GetObjectKind().GroupVersionKind().Kind
		w.Header().Set("Content-Type", "application/json")
		encoder := json.NewEncoder(w)
		if r.URL.Query().Get("watch") != "true" {
			_ = encoder.Encode(map[string]any{
				"apiVersion": version, "kind": kind + "List", "items": []runtime.Object{object},
				"metadata": metav1.ListMeta{ResourceVersion: "1"},
			})
			return
		}
		if r.URL.Query().Get("sendInitialEvents") == "true" {
			_ = encoder.Encode(map[string]any{"type": "ADDED", "object": object})
			_ = encoder.Encode(map[string]any{"type": "BOOKMARK", "object": map[string]any{
				"apiVersion": version, "kind": kind,
				"metadata": metav1.ObjectMeta{
					ResourceVersion: "1", Annotations: map[string]string{"k8s.io/initial-events-end": "true"},
				},
			}})
		}
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)
	return server
}
