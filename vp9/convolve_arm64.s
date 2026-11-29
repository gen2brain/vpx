//go:build arm64 && !noasm

#include "textflag.h"

#define SMLAL(m, n, d)    WORD $(0x0E608000 | ((m) << 16) | ((n) << 5) | (d))
#define SMLAL2(m, n, d)   WORD $(0x4E608000 | ((m) << 16) | ((n) << 5) | (d))
#define SQRSHRUN7(n, d)   WORD $(0x2F198C00 | ((n) << 5) | (d))
#define SQRSHRUN27(n, d)  WORD $(0x6F198C00 | ((n) << 5) | (d))
#define UQXTN(n, d)       WORD $(0x2E214800 | ((n) << 5) | (d))

#define TAP(coef) \
	VLD1  (R11), [V2.B8] \
	VUXTL V2.B8, V2.H8   \
	SMLAL(coef, 2, 0)    \
	SMLAL2(coef, 2, 1)   \
	ADD   R4, R11, R11

// func conv8NEON(dst *byte, dStride int, src *byte, sStride, step, w, h int, f *int16)
TEXT ·conv8NEON(SB), NOSPLIT, $0-64
	MOVD f+56(FP), R8
	MOVH 0(R8), R9
	VDUP R9, V16.H8
	MOVH 2(R8), R9
	VDUP R9, V17.H8
	MOVH 4(R8), R9
	VDUP R9, V18.H8
	MOVH 6(R8), R9
	VDUP R9, V19.H8
	MOVH 8(R8), R9
	VDUP R9, V20.H8
	MOVH 10(R8), R9
	VDUP R9, V21.H8
	MOVH 12(R8), R9
	VDUP R9, V22.H8
	MOVH 14(R8), R9
	VDUP R9, V23.H8

	MOVD dst+0(FP), R0
	MOVD dStride+8(FP), R1
	MOVD src+16(FP), R2
	MOVD sStride+24(FP), R3
	MOVD step+32(FP), R4
	MOVD w+40(FP), R5
	MOVD h+48(FP), R6

row:
	MOVD $0, R7

group:
	ADD  R7, R2, R11
	VEOR V0.B16, V0.B16, V0.B16
	VEOR V1.B16, V1.B16, V1.B16
	TAP(16)
	TAP(17)
	TAP(18)
	TAP(19)
	TAP(20)
	TAP(21)
	TAP(22)
	TAP(23)
	SQRSHRUN7(0, 3)
	SQRSHRUN27(1, 3)
	UQXTN(3, 3)

	ADD R7, R0, R13
	CMP $4, R5
	BEQ store4
	VST1 [V3.D1], (R13)
	B    next

store4:
	VMOV V3.S[0], R14
	MOVW R14, (R13)

next:
	ADD $8, R7
	CMP R5, R7
	BLT group

	ADD  R3, R2
	ADD  R1, R0
	SUB  $1, R6
	CBNZ R6, row
	RET
