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

#define PAIR2(coef) \
	VPMOVZXBW (R11), Y0       \
	ADDQ      R8, R11         \
	VPMOVZXBW (R11), Y1       \
	ADDQ      R8, R11         \
	VPUNPCKLWD Y1, Y0, Y2     \
	VPUNPCKHWD Y1, Y0, Y3     \
	VPMADDWD  coef, Y2, Y2    \
	VPMADDWD  coef, Y3, Y3    \
	VPADDD    Y2, Y4, Y4      \
	VPADDD    Y3, Y5, Y5

// func conv8AVX2(dst *byte, dStride int, src *byte, sStride, step, w, h int, f *int16)
TEXT ·conv8AVX2(SB), NOSPLIT, $0-64
	MOVQ         f+56(FP), AX
	VPBROADCASTD 0(AX), Y8
	VPBROADCASTD 4(AX), Y9
	VPBROADCASTD 8(AX), Y10
	VPBROADCASTD 12(AX), Y11
	MOVL         $64, BX
	MOVQ         BX, X13
	VPBROADCASTD X13, Y13

	MOVQ dst+0(FP), DI
	MOVQ dStride+8(FP), DX
	MOVQ src+16(FP), SI
	MOVQ sStride+24(FP), BX
	MOVQ step+32(FP), R8
	MOVQ w+40(FP), CX
	MOVQ h+48(FP), R10

row2:
	XORQ R9, R9

group2:
	LEAQ   (SI)(R9*1), R11
	VPXOR  Y4, Y4, Y4
	VPXOR  Y5, Y5, Y5
	PAIR2(Y8)
	PAIR2(Y9)
	PAIR2(Y10)
	PAIR2(Y11)

	VPADDD     Y13, Y4, Y4
	VPADDD     Y13, Y5, Y5
	VPSRAD     $7, Y4, Y4
	VPSRAD     $7, Y5, Y5
	VPACKSSDW  Y5, Y4, Y4
	VPACKUSWB  Y4, Y4, Y4
	VPERMQ     $0x08, Y4, Y4
	VMOVDQU    X4, (DI)(R9*1)

	ADDQ $16, R9
	CMPQ R9, CX
	JLT  group2

	ADDQ BX, SI
	ADDQ DX, DI
	DECQ R10
	JNZ  row2
	VZEROUPPER
	RET

#define PAIRW(coef) \
	MOVOU     (R11), X0     \
	ADDQ      R8, R11       \
	MOVOU     (R11), X1     \
	ADDQ      R8, R11       \
	MOVO      X0, X2        \
	PUNPCKLWL X1, X0        \
	PUNPCKHWL X1, X2        \
	PMADDWL   coef, X0      \
	PMADDWL   coef, X2      \
	PADDL     X0, X4        \
	PADDL     X2, X5

// func conv8wSSE(dst *uint16, dStride int, src *uint16, sStride, step, w, h int, f *int16, maxV int)
TEXT ·conv8wSSE(SB), NOSPLIT, $0-72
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
	MOVQ  maxV+64(FP), AX
	MOVQ  AX, X14
	PSHUFLW $0, X14, X14
	PSHUFD  $0, X14, X14

	MOVQ dst+0(FP), DI
	MOVQ dStride+8(FP), DX
	SHLQ $1, DX
	MOVQ src+16(FP), SI
	MOVQ sStride+24(FP), BX
	SHLQ $1, BX
	MOVQ step+32(FP), R8
	SHLQ $1, R8
	MOVQ w+40(FP), CX
	SHLQ $1, CX
	MOVQ h+48(FP), R10

roww:
	XORQ R9, R9

groupw:
	LEAQ (SI)(R9*1), R11
	PXOR X4, X4
	PXOR X5, X5
	PAIRW(X8)
	PAIRW(X9)
	PAIRW(X10)
	PAIRW(X11)

	PADDL    X13, X4
	PADDL    X13, X5
	PSRAL    $7, X4
	PSRAL    $7, X5
	PACKSSLW X5, X4
	PMAXSW   X12, X4
	PMINSW   X14, X4

	CMPQ CX, $8
	JE   store4w
	MOVOU X4, (DI)(R9*1)
	JMP  nextw

store4w:
	MOVQ X4, (DI)(R9*1)

nextw:
	ADDQ $16, R9
	CMPQ R9, CX
	JLT  groupw

	ADDQ BX, SI
	ADDQ DX, DI
	DECQ R10
	JNZ  roww
	RET

#define PAIRW2(coef) \
	VMOVDQU    (R11), Y0      \
	ADDQ       R8, R11        \
	VMOVDQU    (R11), Y1      \
	ADDQ       R8, R11        \
	VPUNPCKLWD Y1, Y0, Y2     \
	VPUNPCKHWD Y1, Y0, Y3     \
	VPMADDWD   coef, Y2, Y2   \
	VPMADDWD   coef, Y3, Y3   \
	VPADDD     Y2, Y4, Y4     \
	VPADDD     Y3, Y5, Y5

// func conv8wAVX2(dst *uint16, dStride int, src *uint16, sStride, step, w, h int, f *int16, maxV int)
TEXT ·conv8wAVX2(SB), NOSPLIT, $0-72
	MOVQ         f+56(FP), AX
	VPBROADCASTD 0(AX), Y8
	VPBROADCASTD 4(AX), Y9
	VPBROADCASTD 8(AX), Y10
	VPBROADCASTD 12(AX), Y11
	MOVL         $64, BX
	MOVQ         BX, X13
	VPBROADCASTD X13, Y13
	MOVQ         maxV+64(FP), BX
	MOVQ         BX, X14
	VPBROADCASTW X14, Y14
	VPXOR        Y12, Y12, Y12

	MOVQ dst+0(FP), DI
	MOVQ dStride+8(FP), DX
	SHLQ $1, DX
	MOVQ src+16(FP), SI
	MOVQ sStride+24(FP), BX
	SHLQ $1, BX
	MOVQ step+32(FP), R8
	SHLQ $1, R8
	MOVQ w+40(FP), CX
	SHLQ $1, CX
	MOVQ h+48(FP), R10

roww2:
	XORQ R9, R9

groupw2:
	LEAQ   (SI)(R9*1), R11
	VPXOR  Y4, Y4, Y4
	VPXOR  Y5, Y5, Y5
	PAIRW2(Y8)
	PAIRW2(Y9)
	PAIRW2(Y10)
	PAIRW2(Y11)

	VPADDD    Y13, Y4, Y4
	VPADDD    Y13, Y5, Y5
	VPSRAD    $7, Y4, Y4
	VPSRAD    $7, Y5, Y5
	VPACKSSDW Y5, Y4, Y4
	VPMAXSW   Y12, Y4, Y4
	VPMINSW   Y14, Y4, Y4
	VMOVDQU   Y4, (DI)(R9*1)

	ADDQ $32, R9
	CMPQ R9, CX
	JLT  groupw2

	ADDQ BX, SI
	ADDQ DX, DI
	DECQ R10
	JNZ  roww2
	VZEROUPPER
	RET
