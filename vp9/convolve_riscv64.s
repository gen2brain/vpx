//go:build riscv64 && riscv64.rva23u64 && go1.26 && !noasm

#include "textflag.h"

#define TAP(coef) \
	VSETVLI  X28, E8, M1, TA, MA, X0 \
	VLE8V    (X7), V1                \
	ADD      X14, X7                 \
	VSETVLI  X28, E16, M2, TA, MA, X0 \
	VZEXTVF2 V1, V10                 \
	VWMACCVX V10, coef, V20

// func conv8RVV(dst *byte, dStride int, src *byte, sStride, step, w, h int, f *int16)
TEXT ·conv8RVV(SB), NOSPLIT, $0-64
	MOV dst+0(FP), X10
	MOV dStride+8(FP), X11
	MOV src+16(FP), X12
	MOV sStride+24(FP), X13
	MOV step+32(FP), X14
	MOV w+40(FP), X15
	MOV h+48(FP), X16
	MOV f+56(FP), X17

	MOVH 0(X17), X18
	MOVH 2(X17), X19
	MOVH 4(X17), X20
	MOVH 6(X17), X21
	MOVH 8(X17), X22
	MOVH 10(X17), X23
	MOVH 12(X17), X24
	MOVH 14(X17), X25

	MOV $64, X26
	MOV $255, X9

row:
	MOV X0, X29

group:
	SUB     X29, X15, X5
	VSETVLI X5, E16, M2, TA, MA, X28
	ADD     X29, X12, X7

	VSETVLI  X28, E8, M1, TA, MA, X0
	VLE8V    (X7), V1
	ADD      X14, X7
	VSETVLI  X28, E16, M2, TA, MA, X0
	VZEXTVF2 V1, V10
	VWMULVX  X18, V10, V20

	TAP(X19)
	TAP(X20)
	TAP(X21)
	TAP(X22)
	TAP(X23)
	TAP(X24)
	TAP(X25)

	VSETVLI X28, E32, M4, TA, MA, X0
	VADDVX  X26, V20, V20
	VSRAVI  $7, V20, V20
	VMAXVX  X0, V20, V20
	VMINVX  X9, V20, V20
	VSETVLI X28, E16, M2, TA, MA, X0
	VNSRLWI $0, V20, V12
	VSETVLI X28, E8, M1, TA, MA, X0
	VNSRLWI $0, V12, V1
	ADD     X29, X10, X7
	VSE8V   V1, (X7)

	ADD X28, X29
	BLT X29, X15, group

	ADD X13, X12
	ADD X11, X10
	ADDI $-1, X16, X16
	BNE X16, X0, row
	RET

#define TAPW(coef) \
	VLE16V   (X7), V10 \
	ADD      X14, X7   \
	VWMACCVX V10, coef, V20

// func conv8wRVV(dst *uint16, dStride int, src *uint16, sStride, step, w, h int, f *int16, maxV int)
TEXT ·conv8wRVV(SB), NOSPLIT, $0-72
	MOV dst+0(FP), X10
	MOV dStride+8(FP), X11
	SLLI $1, X11, X11
	MOV src+16(FP), X12
	MOV sStride+24(FP), X13
	SLLI $1, X13, X13
	MOV step+32(FP), X14
	SLLI $1, X14, X14
	MOV w+40(FP), X15
	MOV h+48(FP), X16
	MOV f+56(FP), X17
	MOV maxV+64(FP), X9

	MOVH 0(X17), X18
	MOVH 2(X17), X19
	MOVH 4(X17), X20
	MOVH 6(X17), X21
	MOVH 8(X17), X22
	MOVH 10(X17), X23
	MOVH 12(X17), X24
	MOVH 14(X17), X25
	MOV  $64, X26

roww:
	MOV X0, X29

groupw:
	SUB     X29, X15, X5
	VSETVLI X5, E16, M2, TA, MA, X28
	SLLI    $1, X29, X6
	ADD     X6, X12, X7

	VLE16V  (X7), V10
	ADD     X14, X7
	VWMULVX X18, V10, V20

	TAPW(X19)
	TAPW(X20)
	TAPW(X21)
	TAPW(X22)
	TAPW(X23)
	TAPW(X24)
	TAPW(X25)

	VSETVLI X28, E32, M4, TA, MA, X0
	VADDVX  X26, V20, V20
	VSRAVI  $7, V20, V20
	VMAXVX  X0, V20, V20
	VMINVX  X9, V20, V20
	VSETVLI X28, E16, M2, TA, MA, X0
	VNSRLWI $0, V20, V12
	ADD     X6, X10, X7
	VSE16V  V12, (X7)

	ADD X28, X29
	BLT X29, X15, groupw

	ADD X13, X12
	ADD X11, X10
	ADDI $-1, X16, X16
	BNE X16, X0, roww
	RET
