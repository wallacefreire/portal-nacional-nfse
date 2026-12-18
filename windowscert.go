package main

import (
	"crypto"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	crypt32               = syscall.NewLazyDLL("crypt32.dll")
	ncrypt                = syscall.NewLazyDLL("ncrypt.dll")
	acquireCertificateKey = crypt32.NewProc("CryptAcquireCertificatePrivateKey")
	ncryptSignHash        = ncrypt.NewProc("NCryptSignHash")
	ncryptFreeObject      = ncrypt.NewProc("NCryptFreeObject")
	errUnsupportedKey     = errors.New("a chave do certificado não aceita esse tipo de assinatura")
)

const (
	acquireSilent       = 0x40
	acquirePreferNCrypt = 0x20000
	ncryptKeySpec       = 0xFFFFFFFF
	ncryptSilent        = 0x40
	padPKCS1            = 0x2
	padPSS              = 0x8
)

// windowsKey assina pelo Windows: a chave do CertiSeguro não é exportável e nunca passa pelo programa.
type windowsKey struct {
	handle uintptr
	public *rsa.PublicKey
}

type pkcs1Padding struct {
	algorithm *uint16
}

type pssPadding struct {
	algorithm  *uint16
	saltLength uint32
}

func (key *windowsKey) Public() crypto.PublicKey { return key.public }

func (key *windowsKey) Sign(_ io.Reader, digest []byte, options crypto.SignerOpts) ([]byte, error) {
	names := map[crypto.Hash]string{
		crypto.SHA1:   "SHA1",
		crypto.SHA256: "SHA256",
		crypto.SHA384: "SHA384",
		crypto.SHA512: "SHA512",
	}
	name := names[options.HashFunc()]
	if name == "" || len(digest) != options.HashFunc().Size() {
		return nil, errUnsupportedKey
	}
	algorithm, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}

	signature := make([]byte, key.public.Size())
	var size uint32
	var status uintptr

	if _, ok := options.(*rsa.PSSOptions); ok {
		// No TLS o sal do PSS tem sempre o tamanho do hash.
		padding := pssPadding{algorithm, uint32(len(digest))}
		status, _, _ = ncryptSignHash.Call(key.handle, uintptr(unsafe.Pointer(&padding)),
			uintptr(unsafe.Pointer(&digest[0])), uintptr(len(digest)),
			uintptr(unsafe.Pointer(&signature[0])), uintptr(len(signature)),
			uintptr(unsafe.Pointer(&size)), padPSS|ncryptSilent)
	} else {
		padding := pkcs1Padding{algorithm}
		status, _, _ = ncryptSignHash.Call(key.handle, uintptr(unsafe.Pointer(&padding)),
			uintptr(unsafe.Pointer(&digest[0])), uintptr(len(digest)),
			uintptr(unsafe.Pointer(&signature[0])), uintptr(len(signature)),
			uintptr(unsafe.Pointer(&size)), padPKCS1|ncryptSilent)
	}
	runtime.KeepAlive(key)

	if status != 0 {
		return nil, fmt.Errorf("o Windows não assinou com o certificado (0x%x)", uint32(status))
	}
	return signature[:size], nil
}

// activeCertificate procura, nos certificados do usuário no Windows, o da raiz pedida.
// O CertiSeguro só deixa lá a empresa que está ligada. Devolve leaf nil se não for a pedida.
func activeCertificate(root string) (tls.Certificate, *x509.Certificate, error) {
	name, err := syscall.UTF16PtrFromString("MY")
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	store, err := syscall.CertOpenSystemStore(0, name)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("abrindo os certificados do Windows: %w", err)
	}
	defer syscall.CertCloseStore(store, 0)

	var chosen *x509.Certificate
	var chosenKey *windowsKey
	var keyErr error

	// Cada chamada solta o contexto anterior, e no fim da lista o Windows devolve nil.
	for context, err := syscall.CertEnumCertificatesInStore(store, nil); err == nil && context != nil; context, err = syscall.CertEnumCertificatesInStore(store, context) {
		encoded := append([]byte(nil), unsafe.Slice(context.EncodedCert, context.Length)...)
		leaf, err := x509.ParseCertificate(encoded)
		if err != nil || !belongsToRoot(leaf.Subject.CommonName, root) {
			continue
		}
		if chosen != nil && !leaf.NotAfter.After(chosen.NotAfter) {
			continue
		}

		key, err := acquireKey(context, leaf)
		if err != nil {
			keyErr = err
			continue
		}
		chosen, chosenKey = leaf, key
	}

	if chosen == nil {
		return tls.Certificate{}, nil, keyErr
	}

	return tls.Certificate{
		Certificate: withAuthorities(chosen),
		PrivateKey:  chosenKey,
		Leaf:        chosen,
	}, chosen, nil
}

func acquireKey(context *syscall.CertContext, leaf *x509.Certificate) (*windowsKey, error) {
	public, ok := leaf.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, errUnsupportedKey
	}

	var handle uintptr
	var keySpec, mustFree uint32
	ok32, _, err := acquireCertificateKey.Call(uintptr(unsafe.Pointer(context)),
		acquirePreferNCrypt|acquireSilent, 0,
		uintptr(unsafe.Pointer(&handle)), uintptr(unsafe.Pointer(&keySpec)), uintptr(unsafe.Pointer(&mustFree)))
	if ok32 == 0 {
		return nil, fmt.Errorf("o Windows não liberou a chave do certificado: %w", err)
	}
	if keySpec != ncryptKeySpec {
		return nil, errUnsupportedKey
	}

	key := &windowsKey{handle: handle, public: public}
	if mustFree != 0 {
		runtime.SetFinalizer(key, func(key *windowsKey) { ncryptFreeObject.Call(key.handle) })
	}
	return key, nil
}

// rootOf lê a raiz de 8 dígitos do CNPJ no fim do nome do e-CNPJ ("EMPRESA:11111111000191").
// CPF, de 11 dígitos, e nome sem CNPJ devolvem "".
func rootOf(commonName string) string {
	cnpj := commonName[strings.LastIndex(commonName, ":")+1:]
	if len(cnpj) != 14 || onlyDigits(cnpj) != cnpj {
		return ""
	}
	return cnpj[:8]
}

func belongsToRoot(commonName, root string) bool {
	return len(root) == 8 && rootOf(commonName) == root
}

// companyOf monta a empresa a partir do nome do e-CNPJ ("EMPRESA LTDA:11111111000191"),
// para a que está ligada no CertiSeguro e ainda não entrou no CSV. Só conhece o CNPJ
// do certificado: as filiais dela só aparecem quando ela entrar no CSV.
func companyOf(commonName string) *Company {
	root := rootOf(commonName)
	if root == "" {
		return nil
	}
	separator := strings.LastIndex(commonName, ":")
	name := strings.TrimSpace(commonName[:separator])
	if name == "" {
		name = root
	}
	return &Company{Name: name, Root: root, CNPJs: []string{commonName[separator+1:]}}
}

// activeCompanies devolve as empresas dos e-CNPJ que estão no repositório do Windows do usuário.
// O CertiSeguro deixa lá só a empresa ligada, então em geral é uma. Lê apenas o nome,
// não toca na chave privada, então não dispara 2FA. Sem repositório, devolve lista vazia.
func activeCompanies() []*Company {
	name, err := syscall.UTF16PtrFromString("MY")
	if err != nil {
		return nil
	}
	store, err := syscall.CertOpenSystemStore(0, name)
	if err != nil {
		return nil
	}
	defer syscall.CertCloseStore(store, 0)

	seen := map[string]bool{}
	var companies []*Company
	for context, err := syscall.CertEnumCertificatesInStore(store, nil); err == nil && context != nil; context, err = syscall.CertEnumCertificatesInStore(store, context) {
		encoded := unsafe.Slice(context.EncodedCert, context.Length)
		leaf, err := x509.ParseCertificate(encoded)
		if err != nil {
			continue
		}
		if company := companyOf(leaf.Subject.CommonName); company != nil && !seen[company.Root] {
			seen[company.Root] = true
			companies = append(companies, company)
		}
	}
	return companies
}
