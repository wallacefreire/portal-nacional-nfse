package main

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLockInstanceAllowsOnlyOne(t *testing.T) {
	dir := t.TempDir()

	first, err := lockInstance(dir, 1)
	if err != nil || first == nil {
		t.Fatalf("a primeira deveria pegar a trava: %v, %v", first, err)
	}

	second, err := lockInstance(dir, 1)
	if err != nil || second != nil {
		t.Fatalf("a segunda não deveria pegar a trava: %v, %v", second, err)
	}

	// É o caso da atualização: a versão nova espera a antiga sair.
	time.AfterFunc(700*time.Millisecond, func() { syscall.CloseHandle(first.lock) })
	third, err := lockInstance(dir, 10)
	if err != nil || third == nil {
		t.Fatalf("deveria pegar a trava depois de solta: %v, %v", third, err)
	}
	syscall.CloseHandle(third.lock)
}

func TestListenReusesLastPort(t *testing.T) {
	dir := t.TempDir()

	first, _ := lockInstance(dir, 1)
	listener, port, err := first.listen()
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForPort(dir, 0); got != port {
		t.Errorf("porta registrada %d, esperava %d", got, port)
	}
	listener.Close()
	syscall.CloseHandle(first.lock)

	second, _ := lockInstance(dir, 1)
	defer syscall.CloseHandle(second.lock)
	if got := readPort(dir); got != 0 {
		t.Errorf("a porta antiga deveria sumir até a nova abrir, mas veio %d", got)
	}
	listener, again, err := second.listen()
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if again != port {
		t.Errorf("deveria repetir a porta %d, mas usou %d", port, again)
	}
}

func TestListenWhenLastPortIsTaken(t *testing.T) {
	dir := t.TempDir()

	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	taken := other.Addr().(*net.TCPAddr).Port
	os.WriteFile(portFile(dir), []byte(strconv.Itoa(taken)), 0o644)

	instance, _ := lockInstance(dir, 1)
	defer syscall.CloseHandle(instance.lock)
	listener, port, err := instance.listen()
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if port == taken {
		t.Errorf("usou a porta %d, que é de outra pessoa", port)
	}
}

func TestWithoutDomain(t *testing.T) {
	for name, want := range map[string]string{
		`SERVIDOR\EMPRESA.FULANO`: "EMPRESA.FULANO",
		"EMPRESA.FULANO":          "EMPRESA.FULANO",
	} {
		if got := withoutDomain(name); got != want {
			t.Errorf("withoutDomain(%q) deu %q, esperava %q", name, got, want)
		}
	}
}

func TestAnnounce(t *testing.T) {
	status := http.StatusNoContent
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.URL.Path != "/portal-nacional/aviso" {
			t.Errorf("requisição errada: %s %s", r.Method, r.URL.Path)
		}
		if got, want := string(body), `{"usuario":"EMPRESA.FULANO","porta":51234}`; got != want {
			t.Errorf("corpo %s, esperava %s", got, want)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type %q", got)
		}
		if r.Header.Get("Origin") != "" {
			t.Error("não deveria mandar Origin")
		}
		if status == http.StatusFound {
			w.Header().Set("Location", "/login")
		}
		w.WriteHeader(status)
	}))

	if err := announce(server.URL+"/", "EMPRESA.FULANO", 51234); err != nil {
		t.Errorf("204 deveria ser sucesso: %v", err)
	}
	for _, status = range []int{200, 302, 400, 404} {
		if err := announce(server.URL, "EMPRESA.FULANO", 51234); err == nil {
			t.Errorf("%d deveria ser falha", status)
		}
	}

	server.Close()
	if err := announce(server.URL, "EMPRESA.FULANO", 51234); err == nil {
		t.Error("doctracker fora do ar deveria ser falha")
	}
}

func TestMissingPowerShellIsExplained(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "EMPRESA EXEMPLO 11111111000191 senha abcd1234.pfx"), []byte("invalido"), 0o644)
	t.Setenv("PATH", "")

	_, _, err := clientForRoot(Config{CertificatesDir: dir, ConvertedDir: filepath.Join(dir, "conv")}, "11111111")
	if !errors.Is(err, ErrInvalidCertificate) || !strings.Contains(err.Error(), "PowerShell 7") {
		t.Errorf("deveria explicar que falta o PowerShell 7: %v", err)
	}
	if strings.Contains(err.Error(), "abcd1234") {
		t.Error("a senha apareceu na mensagem")
	}
}
