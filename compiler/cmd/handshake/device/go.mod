module tls13/device

go 1.27.1

require (
	github.com/s48/riscv/compiler/runtime v0.0.0
	tls13 v0.0.0
)

replace github.com/s48/riscv/compiler/runtime => ../../../runtime

replace tls13 => ../../../../../tls
