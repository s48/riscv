module github.com/s48/tls/device

go 1.27.1

require (
	github.com/s48/riscv/compiler/runtime v0.0.0
	github.com/s48/tls v0.0.0
)

replace github.com/s48/riscv/compiler/runtime => ../../../runtime

replace github.com/s48/tls => ../../../../../tls
