package rpc

// C1 单测：WithStandalone + WithGatewayOptions 的行为。
//
// 用裸 Server 检查网关装配。WSS 用例还会启动网关，验证客户端的 TLS 和 WebSocket 握手。

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestWithStandalone_SetsBothDisableFlags(t *testing.T) {
	s := newBareServer()
	s.WithStandalone()
	if !s.disableConsul {
		t.Error("WithStandalone 应当设置 disableConsul")
	}
	if !s.disableClient {
		t.Error("WithStandalone 应当设置 disableClient")
	}
}

func TestWithStandalone_IsChainable(t *testing.T) {
	s := newBareServer()
	got := s.WithStandalone()
	if got != s {
		t.Error("WithStandalone 应返回 *Server 自己，支持链式调用")
	}
}

func TestWithStandalone_NoPreServeHooksFromConsul(t *testing.T) {
	s := newBareServer()
	s.WithStandalone()
	hooks := s.buildPreServeHooks()
	if len(hooks) != 0 {
		t.Errorf("standalone 模式下 preServe hooks 应为 0, 实际 %d", len(hooks))
	}
	posts := s.buildPostServeHooks()
	if len(posts) != 0 {
		t.Errorf("standalone 模式下 postServe hooks 应为 0, 实际 %d", len(posts))
	}
}

func TestWithGatewayOptions_AppendsPreServeHook(t *testing.T) {
	s := newBareServer()
	s.WithGatewayOptions(GatewayOptions{TCPPort: "18080"})
	if len(s.beforeOptionals) != 1 {
		t.Errorf("期望 1 个 preServe hook, 实际 %d", len(s.beforeOptionals))
	}
}

// TestWithGatewayOptions_RegistersGateService 通过执行 Hook 断言它确实注册了 GateService。
func TestWithGatewayOptions_RegistersGateService(t *testing.T) {
	s := newBareServer()
	s.WithGatewayOptions(GatewayOptions{TCPPort: "18081"})

	// 直接执行 Hook——Hook 内部只改 s.service，不会起真实 listener
	for _, h := range s.beforeOptionals {
		h(s)
	}
	if len(s.service) != 1 {
		t.Fatalf("期望注册 1 个 service, 实际 %d", len(s.service))
	}
	gs, ok := s.service[0].(*GateService)
	if !ok {
		t.Fatalf("期望 *GateService, 实际 %T", s.service[0])
	}
	if gs.kcpBuilder != nil {
		t.Error("无 KCP option 时 kcpBuilder 应当为 nil")
	}
}

func TestWithGatewayOptions_WithKCP(t *testing.T) {
	kcp := NewKCPBuilder("19999")
	s := newBareServer()
	s.WithGatewayOptions(GatewayOptions{
		TCPPort: "18082",
		KCP:     kcp,
	})
	for _, h := range s.beforeOptionals {
		h(s)
	}
	if len(s.service) != 1 {
		t.Fatalf("期望 1 个 service, 实际 %d", len(s.service))
	}
	gs := s.service[0].(*GateService)
	if gs.kcpBuilder == nil {
		t.Error("传入 KCP option 后 GateService.kcpBuilder 应当非 nil")
	}
}

// TestWithGatewayOptions_DeprecatedAliases 验证老 API 薄包装能转到新 API。
func TestWithGatewayOptions_DeprecatedAliases(t *testing.T) {
	// WithGateway
	s1 := newBareServer()
	s1.WithGateway("18083")
	if len(s1.beforeOptionals) != 1 {
		t.Error("WithGateway 应注册 1 个 hook")
	}

	// WithGatewayWS
	s2 := newBareServer()
	s2.WithGatewayWS("18084", "/ws")
	if len(s2.beforeOptionals) != 1 {
		t.Error("WithGatewayWS 应注册 1 个 hook")
	}

	// WithGatewayWSS
	s3 := newBareServer()
	s3.WithGatewayWSS("18085", "/wss", "key.pem", "cert.pem")
	if len(s3.beforeOptionals) != 1 {
		t.Error("WithGatewayWSS 应注册 1 个 hook")
	}
}

// TestGatewayWSSHandshake 验证两个公开入口都能加载证书和私钥，并完成真实的 WSS 握手。
func TestGatewayWSSHandshake(t *testing.T) {
	certFile, keyFile, roots := writeLoopbackWSSCertificate(t)
	for _, tc := range []struct {
		name      string
		configure func(*Server, string)
	}{
		{"WithGatewayOptions", func(s *Server, port string) {
			s.WithGatewayOptions(GatewayOptions{TCPPort: port, WSPath: "/wss", WSTLSCert: certFile, WSTLSKey: keyFile})
		}},
		{"WithGatewayWSS", func(s *Server, port string) {
			s.WithGatewayWSS(port, "/wss", keyFile, certFile)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port := strconv.Itoa(freeF2Port(t))
			s := newBareServer()
			tc.configure(s, port)
			for _, hook := range s.beforeOptionals {
				hook(s)
			}
			gate := s.service[0].(*GateService)
			gate.tcpBuilder.(*ServerConfig).address = "127.0.0.1"
			if ok, err := gate.Startup(); err != nil || !ok {
				t.Fatalf("启动 WSS 网关失败：%v", err)
			}
			t.Cleanup(func() {
				if err := gate.StopAccept(); err != nil {
					t.Errorf("关闭 WSS 网关失败：%v", err)
				}
			})

			dialer := websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: roots}}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			for {
				conn, _, err := dialer.DialContext(ctx, "wss://127.0.0.1:"+port+"/wss", nil)
				if err == nil {
					srv := gate.tcpService.(*TCPServer)
					defer waitGateIdle(t, srv)
					defer closeRPCResource(t, "WSS 客户端", conn)
					waitUntil(t, time.Second, func() bool { return srv.connCount.Load() == 1 })
					return
				}
				if ctx.Err() != nil {
					t.Fatalf("WSS 握手失败：%v", err)
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}

func writeLoopbackWSSCertificate(t *testing.T) (certFile, keyFile string, roots *x509.CertPool) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		NotBefore:   time.Now().Add(-time.Minute),
		NotAfter:    time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	certDER, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	if err := os.WriteFile(certFile, certPEM, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0600); err != nil {
		t.Fatal(err)
	}
	roots = x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certPEM) {
		t.Fatal("无法载入测试证书")
	}
	return certFile, keyFile, roots
}

// TestWithGatewayOptions_CompositeWithStandalone 验证 standalone + gateway 的组合。
func TestWithGatewayOptions_CompositeWithStandalone(t *testing.T) {
	s := newBareServer()
	s.WithStandalone().WithGatewayOptions(GatewayOptions{TCPPort: "18086", WSPath: "/ws"})

	pre := s.buildPreServeHooks()
	// standalone → Consul Hook 跳过；只剩用户的 gateway hook
	if len(pre) != 1 {
		t.Errorf("期望 1 个 preServe hook（只有 gateway）, 实际 %d", len(pre))
	}
	post := s.buildPostServeHooks()
	if len(post) != 0 {
		t.Errorf("期望 0 个 postServe hook, 实际 %d", len(post))
	}
}
