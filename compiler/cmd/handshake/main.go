// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Command handshake runs a TLS 1.3 connection between the TLS code,
// compiled by this compiler and run in the emulator as a device, and
// Go's crypto/tls, run natively.  The device program is in device/.
// It is run once as the client and once as the server, or as only one
// with -role.
//
// Each run makes a new Ed25519 root certificate, and a certificate for
// each side signed by it, as mTLS is mandatory.  The device gets its
// certificate, key, the root and the time through files (see the
// device package), and the connection is a local TCP connection, whose
// buffering lets both sides write at once.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"time"

	"github.com/s48/riscv/compiler"
	"github.com/s48/riscv/emulator"
)

var role = flag.String("role", "both", "The device's role: client, server, or both.")
var executable = flag.String("executable", "",
	"Write the device's linked program, as <executable>-<role>, for objdump and addr2line.")
var allocProfile = flag.Bool("allocprofile", false,
	"Print the device's allocations by function and kind (see allocprofile.go).")
var printPatterns = flag.Bool("patterns", false,
	"Print the pattern rules, each preceded by its index, and exit.")

// The names in the certificates, which the device's client checks
// (see the device package).
const (
	deviceName = "device.test"
	peerName   = "peer.test"
)

// What the client sends, and the server echoes.
const message = "hello from the TLS client"

// The device's file descriptors (see the device package).
const (
	connFD = 3
	certFD = 4
	keyFD  = 5
	rootFD = 6
	timeFD = 7
)

func main() {
	// The handshake needs more heap than the compiler's default, so the
	// spaces are as large as the emulator allows, unless -heapspace says
	// otherwise.
	flag.Set("heapspace", strconv.Itoa(emulator.MaxHeapSpaceSize))
	flag.Parse()
	if *printPatterns {
		compiler.PrintPatternRules()
		return
	}
	roles := []string{"client", "server"}
	if *role != "both" {
		roles = []string{*role}
	}
	failed := false
	for _, role := range roles {
		err := run(role)
		if err != nil {
			fmt.Printf("device as %s: %s\n", role, err)
			failed = true
		} else {
			fmt.Printf("device as %s: success\n", role)
		}
	}
	if failed {
		os.Exit(1)
	}
}

// The certificates for one run.
type certificatesT struct {
	rootDER    []byte
	rootPool   *x509.CertPool
	deviceDER  []byte
	deviceSeed []byte
	peer       tls.Certificate
}

// Runs the device in 'role' against crypto/tls in the other role.
func run(role string) error {
	certs, err := makeCertificates()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	deviceConn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		return err
	}
	peerConn, err := listener.Accept()
	if err != nil {
		return err
	}

	cpu, executableName, err := compileDevice(role)
	if err != nil {
		return err
	}
	var profiler *profilerT
	if *allocProfile {
		profiler, err = newProfiler(cpu, executableName)
		if err != nil {
			return err
		}
	}
	timeBytes := binary.BigEndian.AppendUint64(nil, uint64(time.Now().Unix()))
	cpu.Files = map[uint64]io.ReadWriter{
		connFD: deviceConn,
		certFD: bytes.NewBuffer(certs.deviceDER),
		keyFD:  bytes.NewBuffer(certs.deviceSeed),
		rootFD: bytes.NewBuffer(certs.rootDER),
		timeFD: bytes.NewBuffer(timeBytes),
	}

	peerDone := make(chan error, 1)
	go func() {
		peerDone <- runPeer(role, peerConn, certs)
		peerConn.Close()
	}()
	start := time.Now()
	cpu.Run()
	deviceConn.Close()
	peerErr := <-peerDone
	fmt.Printf("device as %s: %s in the emulator\n", role,
		time.Since(start).Round(time.Second))
	if profiler != nil {
		profiler.report(cpu, role)
	}

	if cpu.Trapped() {
		return fmt.Errorf("the device trapped at %X (the peer: %v)", cpu.Pc, peerErr)
	}
	if cpu.ExitStatus != 0 {
		return fmt.Errorf("the device failed at step %d (the peer: %v)",
			cpu.ExitStatus, peerErr)
	}
	return peerErr
}

// Compiles the device program with 'role' as its entry point, and
// returns the CPU with it loaded and the name of the linked program,
// which is written only if -executable or -allocprofile asks for it.
// The compiler's progress messages, which go to stdout, are discarded.
func compileDevice(
	role string,
) (cpu *emulator.CpuT, executableName string, err error) {
	_, file, _, _ := goruntime.Caller(0)
	if *executable != "" {
		executableName = *executable + "-" + role
	} else if *allocProfile {
		dir, err := os.MkdirTemp("", "handshake-")
		if err != nil {
			return nil, "", err
		}
		executableName = filepath.Join(dir, role)
	}
	stdout := os.Stdout
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		return nil, "", err
	}
	os.Stdout = devNull
	defer func() {
		os.Stdout = stdout
		devNull.Close()
		failure := recover()
		if failure != nil {
			err = fmt.Errorf("compiling the device: %v", failure)
		}
	}()
	cpu, _, _ = compiler.CompileModule(filepath.Join(filepath.Dir(file), "device"),
		role, executableName)
	return cpu, executableName, nil
}

// The crypto/tls side: the server, if the device is the client, which
// echoes what the client sends, or the client, which sends the message,
// checks the echo, and closes the connection.
func runPeer(role string, raw net.Conn, certs *certificatesT) error {
	config := &tls.Config{
		Certificates:     []tls.Certificate{certs.peer},
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519},
	}
	if role == "client" {
		config.ClientAuth = tls.RequireAndVerifyClientCert
		config.ClientCAs = certs.rootPool
		config.SessionTicketsDisabled = true
		server := tls.Server(raw, config)
		buffer := make([]byte, len(message))
		_, err := io.ReadFull(server, buffer)
		if err != nil {
			return fmt.Errorf("the crypto/tls server: %w", err)
		}
		_, err = server.Write(buffer)
		if err != nil {
			return fmt.Errorf("the crypto/tls server: %w", err)
		}
		// Wait for the device's close_notify.
		io.Copy(io.Discard, server)
		return nil
	}
	config.RootCAs = certs.rootPool
	config.ServerName = deviceName
	client := tls.Client(raw, config)
	_, err := client.Write([]byte(message))
	if err != nil {
		return fmt.Errorf("the crypto/tls client: %w", err)
	}
	echo := make([]byte, len(message))
	_, err = io.ReadFull(client, echo)
	if err != nil {
		return fmt.Errorf("the crypto/tls client: %w", err)
	}
	if string(echo) != message {
		return fmt.Errorf("the crypto/tls client got %q back", echo)
	}
	return client.Close()
}

// Makes an Ed25519 root, and certificates for the device and the peer
// signed by it, valid from an hour ago until a day from now.
func makeCertificates() (*certificatesT, error) {
	certs := &certificatesT{rootPool: x509.NewCertPool()}
	rootPublic, rootPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	rootTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "handshake test root"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	certs.rootDER, err = x509.CreateCertificate(rand.Reader, rootTemplate,
		rootTemplate, rootPublic, rootPrivate)
	if err != nil {
		return nil, err
	}
	root, err := x509.ParseCertificate(certs.rootDER)
	if err != nil {
		return nil, err
	}
	certs.rootPool.AddCert(root)

	leaf := func(serial int64, name string, public ed25519.PublicKey) ([]byte, error) {
		template := &x509.Certificate{
			SerialNumber:          big.NewInt(serial),
			Subject:               pkix.Name{CommonName: name},
			DNSNames:              []string{name},
			NotBefore:             now.Add(-time.Hour),
			NotAfter:              now.Add(24 * time.Hour),
			BasicConstraintsValid: true,
			KeyUsage:              x509.KeyUsageDigitalSignature,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth,
				x509.ExtKeyUsageClientAuth},
		}
		return x509.CreateCertificate(rand.Reader, template, root, public,
			rootPrivate)
	}

	certs.deviceSeed = make([]byte, ed25519.SeedSize)
	_, err = rand.Read(certs.deviceSeed)
	if err != nil {
		return nil, err
	}
	devicePrivate := ed25519.NewKeyFromSeed(certs.deviceSeed)
	certs.deviceDER, err = leaf(2, deviceName,
		devicePrivate.Public().(ed25519.PublicKey))
	if err != nil {
		return nil, err
	}

	peerPublic, peerPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	peerDER, err := leaf(3, peerName, peerPublic)
	if err != nil {
		return nil, err
	}
	certs.peer = tls.Certificate{Certificate: [][]byte{peerDER},
		PrivateKey: peerPrivate}
	return certs, nil
}
