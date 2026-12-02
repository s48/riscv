// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

// Package device runs one side of a TLS 1.3 connection, using the TLS
// code's tls13 package, compiled for and run in the emulator.  The host
// driver, ../main.go, runs the other side natively with Go's crypto/tls.
//
// Everything comes through the read and write system calls, on these
// file descriptors, which the driver sets up:
//   - connFD: the connection;
//   - certFD: the device's certificate, DER;
//   - keyFD: its Ed25519 private key seed, 32 bytes;
//   - rootFD: the root certificate that both sides' certificates are
//     signed by, DER;
//   - timeFD: the current time, in Unix seconds, 8 bytes, big-endian.
//
// The module's path begins with github.com/s48/tls/, the TLS code's
// module path, so that it may import the TLS code's internal x509
// package, which the root finder needs.
//
// The program is event-driven: between events it calls the garbage
// collector, whose only roots are the package variables, so everything
// that lives from one event to the next is in a package variable, and
// each step is a procedure of its own, whose locals are gone by the
// time of the collection.
package device

import (
	"bytes"

	"github.com/s48/riscv/compiler/runtime"
	"github.com/s48/riscv/compiler/runtime/primitives"

	"github.com/s48/tls/internal/x509"
	"github.com/s48/tls/tls13"
)

const (
	connFD = 3
	certFD = 4
	keyFD  = 5
	rootFD = 6
	timeFD = 7
)

// The name in the peer's certificate, when the device is the client.
const peerName = "peer.test"

// What the client sends, and the server echoes.
const message = "hello from the TLS client"

// The state that lives across events.
var conn *tls13.ConnT
var ownChain [][]byte
var seed [32]byte
var rootDER []byte
var root *x509.CertificateT
var now int64
var pending []byte  // received bytes that are not yet whole records
var received []byte // application data received
var readBuffer [4096]byte

// The most heap in use at the end of any event, just before a
// collection, which each entry point prints when it finishes.
var maxHeapUsed uint64

// Notes the heap in use and collects.
func collect() {
	used := runtime.HeapUsed()
	if maxHeapUsed < used {
		maxHeapUsed = used
	}
	runtime.Collect()
}

// Each entry point returns 0 if all went well, and otherwise the
// number of the step that failed.  It also prints each step's number
// as it starts, to show how far it got, and, if it gets to the end,
// the most heap in use at the end of an event.

// client(n) is the client side: it connects, sends the message, checks
// that the server echoes it, and closes the connection.
func client(n int) int {
	print(1)
	if !provision() {
		return 1
	}
	print(2)
	if !startClient() {
		return 2
	}
	collect()
	print(3)
	for !conn.Established() {
		if conn.Failed() || !readAndProcess() {
			return 3
		}
		collect()
	}
	print(4)
	if !send([]byte(message)) {
		return 4
	}
	collect()
	print(5)
	for len(received) < len(message) {
		if conn.Failed() || !readAndProcess() {
			return 5
		}
		collect()
	}
	print(6)
	if string(received) != message {
		return 6
	}
	print(7)
	if !closeConn() {
		return 7
	}
	print(int(maxHeapUsed))
	return 0
}

// server(n) is the server side: it accepts the connection, echoes what
// the client sends, and waits for the client to close the connection.
func server(n int) int {
	print(1)
	if !provision() {
		return 1
	}
	print(2)
	conn = tls13.NewServer(ownChain, seed)
	conn.SetClientVerify(now, findRoot)
	collect()
	print(3)
	for !conn.Established() {
		if conn.Failed() || !readAndProcess() {
			return 3
		}
		collect()
	}
	print(4)
	for len(received) < len(message) {
		if conn.Failed() || !readAndProcess() {
			return 4
		}
		collect()
	}
	print(5)
	if !send(received) {
		return 5
	}
	collect()
	print(6)
	for !conn.Closed() {
		if conn.Failed() || !readAndProcess() {
			return 6
		}
		collect()
	}
	print(int(maxHeapUsed))
	return 0
}

// Reads the certificate, key, root and time, and parses the root.
func provision() bool {
	ownChain = [][]byte{readAll(certFD)}
	key := readAll(keyFD)
	rootDER = readAll(rootFD)
	timeBytes := readAll(timeFD)
	if len(key) != 32 || len(timeBytes) != 8 {
		return false
	}
	copy(seed[:], key)
	now = 0
	for _, b := range timeBytes {
		now = now<<8 | int64(b)
	}
	var err error
	root, err = x509.Parse(rootDER)
	return err == nil
}

// All of a file's bytes, up to the end of the file.
func readAll(fd uint64) []byte {
	var all []byte
	for {
		n := primitives.SysRead(fd, readBuffer[:])
		if n <= 0 {
			return all
		}
		all = append(all, readBuffer[:n]...)
	}
}

// The root finder for verifying the peer's chain: the one root, if
// the chain's issuer is its subject.
func findRoot(issuerDN []byte) (*x509.CertificateT, bool) {
	if bytes.Equal(issuerDN, root.Subject) {
		return root, true
	}
	return nil, false
}

func startClient() bool {
	conn = tls13.New(peerName)
	conn.SetVerify(now, findRoot)
	conn.SetClientCert(ownChain, seed)
	out, err := conn.Start()
	return err == nil && write(out)
}

// Reads what is available from the connection, and gives it, with any
// partial record left from before, to the connection, writing what it
// returns and keeping any application data.  It returns false if the
// read fails or finds the end of the connection.
func readAndProcess() bool {
	n := primitives.SysRead(connFD, readBuffer[:])
	if n <= 0 {
		return false
	}
	pending = append(pending, readBuffer[:n]...)
	out, app, rest, _ := conn.ProcessIncoming(pending)
	pending = pending[len(pending)-rest:]
	received = append(received, app...)
	// The output is written even after an error, as it holds the alert.
	return write(out)
}

func send(data []byte) bool {
	out, err := conn.Send(data)
	return err == nil && write(out)
}

func closeConn() bool {
	out, err := conn.Close()
	return err == nil && write(out)
}

// Writes all of 'data' to the connection.
func write(data []byte) bool {
	for 0 < len(data) {
		n := primitives.SysWrite(connFD, data)
		if n <= 0 {
			return false
		}
		data = data[n:]
	}
	return true
}
