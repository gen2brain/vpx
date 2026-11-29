//go:build amd64 && !noasm

#include "textflag.h"

DATA rnd64<>+0(SB)/8, $0x0000004000000040
DATA rnd64<>+8(SB)/8, $0x0000004000000040
GLOBL rnd64<>(SB), RODATA|NOPTR, $16

#define PAIR(coef) \
	MOVQ      (R11), X0     \
	PUNPCKLBW X12, X0       \
	ADDQ      R8, R11       \
	MOVQ      (R11), X1     \
	PUNPCKLBW X12, X1       \
	ADDQ      R8, R11       \
	MOVO      X0, X2        \
	PUNPCKLWL X1, X0        \
	PUNPCKHWL X1, X2        \
	PMADDWL   coef, X0      \
	PMADDWL   coef, X2      \
	PADDL     X0, X4        \
	PADDL     X2, X5

// func conv8SSE(dst *byte, dStride int, src *byte, sStride, step, w, h int, f *int16)
TEXT ·conv8SSE(SB), NOSPLIT, $0-64
	MOVQ f+56(FP), AX
	MOVL 0(AX), BX
	MOVQ BX, X8
	PSHUFD $0, X8, X8
	MOVL 4(AX), BX
	MOVQ BX, X9
	PSHUFD $0, X9, X9
	MOVL 8(AX), BX
	MOVQ BX, X10
	PSHUFD $0, X10, X10
	MOVL 12(AX), BX
	MOVQ BX, X11
	PSHUFD $0, X11, X11
	PXOR  X12, X12
	MOVOU rnd64<>(SB), X13

	MOVQ dst+0(FP), DI
	MOVQ dStride+8(FP), DX
	MOVQ src+16(FP), SI
	MOVQ sStride+24(FP), BX
	MOVQ step+32(FP), R8
	MOVQ w+40(FP), CX
	MOVQ h+48(FP), R10

row:
	XORQ R9, R9

group:
	LEAQ (SI)(R9*1), R11
	PXOR X4, X4
	PXOR X5, X5
	PAIR(X8)
	PAIR(X9)
	PAIR(X10)
	PAIR(X11)

	PADDL    X13, X4
	PADDL    X13, X5
	PSRAL    $7, X4
	PSRAL    $7, X5
	PACKSSLW X5, X4
	PACKUSWB X4, X4

	CMPQ CX, $4
	JE   store4
	MOVQ X4, (DI)(R9*1)
	JMP  next

store4:
	MOVL X4, (DI)(R9*1)

next:
	ADDQ $8, R9
	CMPQ R9, CX
	JLT  group

	ADDQ BX, SI
	ADDQ DX, DI
	DECQ R10
	JNZ  row
	RET
