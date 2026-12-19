//go:build riscv64 && riscv64.rva23u64 && go1.26 && !noasm

#include "textflag.h"

// func argbToRGBARVV(dst *byte, px *uint32, n int)
TEXT ·argbToRGBARVV(SB), NOSPLIT, $0-24
	MOV dst+0(FP), X10
	MOV px+8(FP), X11
	MOV n+16(FP), X12

	MOV $0x000000ff, X14
	MOV $0x00ff0000, X15
	MOV $0xff00ff00, X16

loop:
	BEQ X12, X0, done

	VSETVLI X12, E32, M1, TA, MA, X13

	VLE32V (X11), V1
	VSRLVI $16, V1, V2
	VSLLVI $16, V1, V3
	VANDVX X14, V2, V2
	VANDVX X15, V3, V3
	VANDVX X16, V1, V1
	VORVV  V2, V1, V1
	VORVV  V3, V1, V1
	VSE32V V1, (X10)

	SLLI $2, X13, X17
	ADD  X17, X10
	ADD  X17, X11
	SUB  X13, X12
	JMP  loop

done:
	RET

// func nrgbaToARGBAsm(dst *uint32, src *byte, n int)
TEXT ·nrgbaToARGBAsm(SB), NOSPLIT, $0-24
	MOV dst+0(FP), X10
	MOV src+8(FP), X11
	MOV n+16(FP), X12

	// Byte segments also handle unaligned NRGBA subimages.
pixels:
	VSETVLI   X12, E8, M1, TA, MA, X13
	VLSEG4E8V (X11), V4
	VMVVV     V4, V1
	VMVVV     V6, V4
	VMVVV     V1, V6
	VSSEG4E8V V4, (X10)
	SH2ADD    X10, X13, X10
	SH2ADD    X11, X13, X11
	SUB       X13, X12
	BNEZ      X12, pixels
	RET
