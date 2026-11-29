//go:build riscv64 && riscv64.rva23u64 && go1.26 && !noasm

#include "textflag.h"

// func tr8x8RVV(dst *byte, dStride int, src *byte, sStride int)
TEXT ·tr8x8RVV(SB), NOSPLIT, $0-32
	MOV dst+0(FP), X10
	MOV dStride+8(FP), X11
	MOV src+16(FP), X12
	MOV sStride+24(FP), X13
	MOV $8, X14
	VSETVLI X14, E8, MF2, TA, MA, X0
	MOV $8, X15

col:
	VLSE8V (X12), X13, V1
	VSE8V  V1, (X10)
	ADDI   $1, X12, X12
	ADD    X11, X10
	ADDI   $-1, X15, X15
	BNE    X15, X0, col
	RET

// func tr8x8wRVV(dst *uint16, dStride int, src *uint16, sStride int)
TEXT ·tr8x8wRVV(SB), NOSPLIT, $0-32
	MOV dst+0(FP), X10
	MOV dStride+8(FP), X11
	SLLI $1, X11, X11
	MOV src+16(FP), X12
	MOV sStride+24(FP), X13
	SLLI $1, X13, X13
	MOV $8, X14
	VSETVLI X14, E16, M1, TA, MA, X0
	MOV $8, X15

colw:
	VLSE16V (X12), X13, V1
	VSE16V  V1, (X10)
	ADDI    $2, X12, X12
	ADD     X11, X10
	ADDI    $-1, X15, X15
	BNE     X15, X0, colw
	RET
