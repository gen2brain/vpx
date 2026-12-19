//go:build amd64 && !noasm

#include "textflag.h"

// func sseSSE(a, b *byte, size int) int
TEXT ·sseSSE(SB), NOSPLIT, $0-32
	MOVQ a+0(FP), SI
	MOVQ b+8(FP), DI
	MOVQ size+16(FP), CX

	PXOR X0, X0
	PXOR X7, X7
	MOVQ CX, DX

	CMPQ CX, $16
	JE   loop16
	CMPQ CX, $8
	JE   loop8

loop4:
	MOVL      (SI), X1
	MOVL      (DI), X2
	PUNPCKLBW X7, X1
	PUNPCKLBW X7, X2
	PSUBW     X2, X1
	PMADDWL   X1, X1
	PADDD     X1, X0
	ADDQ      $32, SI
	ADDQ      $32, DI
	DECQ      DX
	JNZ       loop4
	JMP       done

loop8:
	MOVQ      (SI), X1
	MOVQ      (DI), X2
	PUNPCKLBW X7, X1
	PUNPCKLBW X7, X2
	PSUBW     X2, X1
	PMADDWL   X1, X1
	PADDD     X1, X0
	ADDQ      $32, SI
	ADDQ      $32, DI
	DECQ      DX
	JNZ       loop8
	JMP       done

loop16:
	MOVOU     (SI), X1
	MOVOU     (DI), X2
	MOVOU     X1, X3
	MOVOU     X2, X4
	PUNPCKLBW X7, X1
	PUNPCKHBW X7, X3
	PUNPCKLBW X7, X2
	PUNPCKHBW X7, X4
	PSUBW     X2, X1
	PSUBW     X4, X3
	PMADDWL   X1, X1
	PMADDWL   X3, X3
	PADDD     X1, X0
	PADDD     X3, X0
	ADDQ      $32, SI
	ADDQ      $32, DI
	DECQ      DX
	JNZ       loop16

done:
	MOVOU  X0, X1
	PSRLDQ $8, X1
	PADDD  X1, X0
	MOVOU  X0, X1
	PSRLDQ $4, X1
	PADDD  X1, X0
	MOVL   X0, AX
	MOVQ   AX, ret+24(FP)
	RET

DATA fk88p<>+0(SB)/8, $0x0008000800080008
DATA fk88p<>+8(SB)/8, $0x0008000800080008
GLOBL fk88p<>(SB), RODATA|NOPTR, $16

DATA fk88m<>+0(SB)/8, $0xfff80008fff80008
DATA fk88m<>+8(SB)/8, $0xfff80008fff80008
GLOBL fk88m<>(SB), RODATA|NOPTR, $16

DATA fkap<>+0(SB)/8, $0x08a914e808a914e8
DATA fkap<>+8(SB)/8, $0x08a914e808a914e8
GLOBL fkap<>(SB), RODATA|NOPTR, $16

DATA fkam<>+0(SB)/8, $0xeb1808a9eb1808a9
DATA fkam<>+8(SB)/8, $0xeb1808a9eb1808a9
GLOBL fkam<>(SB), RODATA|NOPTR, $16

DATA fk1812<>+0(SB)/8, $0x0000071400000714
DATA fk1812<>+8(SB)/8, $0x0000071400000714
GLOBL fk1812<>(SB), RODATA|NOPTR, $16

DATA fk937<>+0(SB)/8, $0x000003a9000003a9
DATA fk937<>+8(SB)/8, $0x000003a9000003a9
GLOBL fk937<>(SB), RODATA|NOPTR, $16

DATA fkbp<>+0(SB)/8, $0x14e808a914e808a9
DATA fkbp<>+8(SB)/8, $0x14e808a914e808a9
GLOBL fkbp<>(SB), RODATA|NOPTR, $16

DATA fkbm<>+0(SB)/8, $0x08a9eb1808a9eb18
DATA fkbm<>+8(SB)/8, $0x08a9eb1808a9eb18
GLOBL fkbm<>(SB), RODATA|NOPTR, $16

DATA fk12001<>+0(SB)/8, $0x00012ee000012ee0
DATA fk12001<>+8(SB)/8, $0x00012ee000012ee0
GLOBL fk12001<>(SB), RODATA|NOPTR, $16

DATA fk51000<>+0(SB)/8, $0x0000c7380000c738
DATA fk51000<>+8(SB)/8, $0x0000c7380000c738
GLOBL fk51000<>(SB), RODATA|NOPTR, $16

DATA fkseven<>+0(SB)/8, $0x0007000700070007
DATA fkseven<>+8(SB)/8, $0x0007000700070007
GLOBL fkseven<>(SB), RODATA|NOPTR, $16

// func fTransformSSE(src, ref *byte, out *int16)
TEXT ·fTransformSSE(SB), NOSPLIT, $0-24
	MOVQ src+0(FP), SI
	MOVQ ref+8(FP), DI
	MOVQ out+16(FP), DX

	PXOR X7, X7

	MOVQ      (SI), X0
	MOVQ      32(SI), X1
	MOVQ      64(SI), X2
	MOVQ      96(SI), X3
	PUNPCKLWL X1, X0
	PUNPCKLWL X3, X2

	MOVQ      (DI), X4
	MOVQ      32(DI), X5
	MOVQ      64(DI), X6
	MOVQ      96(DI), X8
	PUNPCKLWL X5, X4
	PUNPCKLWL X8, X6

	PUNPCKLBW X7, X0
	PUNPCKLBW X7, X2
	PUNPCKLBW X7, X4
	PUNPCKLBW X7, X6

	PSUBW X4, X0
	PSUBW X6, X2

	PSHUFHW $0xb1, X0, X0
	PSHUFHW $0xb1, X2, X2

	MOVOU      X0, X1
	PUNPCKLQDQ X2, X0
	PUNPCKHQDQ X2, X1

	MOVOU X0, X3
	PADDW X1, X0
	PSUBW X1, X3

	MOVOU   X0, X4
	PMADDWL fk88p<>(SB), X0
	PMADDWL fk88m<>(SB), X4

	MOVOU   X3, X5
	PMADDWL fkap<>(SB), X3
	PMADDWL fkam<>(SB), X5
	PADDL   fk1812<>(SB), X3
	PADDL   fk937<>(SB), X5
	PSRAL   $9, X3
	PSRAL   $9, X5

	PACKSSLW X4, X0
	PACKSSLW X5, X3

	MOVOU     X0, X1
	PUNPCKLWL X3, X0
	PUNPCKHWL X3, X1

	MOVOU     X0, X2
	PUNPCKHLQ X1, X2
	PUNPCKLLQ X1, X0
	PSHUFD    $0x4e, X2, X2

	MOVOU X0, X3
	PSUBW X2, X3

	MOVOU      X3, X4
	PUNPCKHQDQ X3, X4

	MOVOU     X4, X5
	PUNPCKLWL X3, X5

	MOVOU   X5, X6
	PMADDWL fkbp<>(SB), X5
	PMADDWL fkbm<>(SB), X6
	PADDL   fk12001<>(SB), X5
	PADDL   fk51000<>(SB), X6
	PSRAL   $16, X5
	PSRAL   $16, X6

	PACKSSLW X5, X5
	PACKSSLW X6, X6

	PXOR    X8, X8
	PCMPEQW X8, X3
	PADDW   X3, X5

	MOVOU X0, X9
	PADDW X2, X9

	MOVOU      X9, X10
	PUNPCKHQDQ X9, X10

	PADDW fkseven<>(SB), X9

	MOVOU X9, X11
	PADDW X10, X9
	PSUBW X10, X11
	PSRAW $4, X9
	PSRAW $4, X11

	PUNPCKLQDQ X5, X9
	PUNPCKLQDQ X6, X11

	MOVOU X9, (DX)
	MOVOU X11, 16(DX)
	RET

DATA qk2047<>+0(SB)/8, $0x07ff07ff07ff07ff
DATA qk2047<>+8(SB)/8, $0x07ff07ff07ff07ff
GLOBL qk2047<>(SB), RODATA|NOPTR, $16

#define QHALF(inoff, moff, bias0, bias1) \
	MOVOU     inoff(SI), X0      \
	PXOR      X1, X1             \
	PCMPGTW   X0, X1             \
	PXOR      X1, X0             \
	PSUBW     X1, X0             \
	MOVOU     384+moff(DX), X6   \
	PADDW     X6, X0             \
	MOVOU     352+moff(DX), X6   \
	MOVOU     X0, X2             \
	PMULHUW   X6, X0             \
	PMULLW    X6, X2             \
	MOVOU     X2, X3             \
	PUNPCKLWL X0, X2             \
	PUNPCKHWL X0, X3             \
	MOVOU     bias0(DX), X6      \
	PADDL     X6, X2             \
	MOVOU     bias1(DX), X6      \
	PADDL     X6, X3             \
	PSRAL     $17, X2            \
	PSRAL     $17, X3            \
	PACKSSLW  X3, X2             \
	MOVOU     qk2047<>(SB), X4   \
	PMINSW    X4, X2             \
	MOVOU     320+moff(DX), X6   \
	MOVOU     X2, X5             \
	PMULLW    X6, X5             \
	PXOR      X1, X2             \
	PSUBW     X1, X2             \
	PXOR      X1, X5             \
	PSUBW     X1, X5             \
	MOVOU     X2, inoff(DI)      \
	MOVOU     X5, inoff(SI)

// func quantizeSSE(in, out *int16, m *qmatrix)
TEXT ·quantizeSSE(SB), NOSPLIT, $0-24
	MOVQ in+0(FP), SI
	MOVQ out+8(FP), DI
	MOVQ m+16(FP), DX

	QHALF(0, 0, 128, 144)
	QHALF(16, 16, 160, 176)
	RET

// func replayTokensStep(buf *uint16, n int, proba, shift, norm *uint8, state *[3]uint64) int
TEXT ·replayTokensStep(SB), NOSPLIT, $0-56
	MOVQ buf+0(FP), SI
	MOVQ n+8(FP), DI
	MOVQ proba+16(FP), R8
	MOVQ shift+24(FP), R9
	MOVQ norm+32(FP), R10
	MOVQ state+40(FP), AX
	MOVQ (AX), R11
	MOVQ 8(AX), R12
	MOVQ 16(AX), R13
	XORL DX, DX
loop:
	MOVWLZX (SI)(DX*2), BX
	MOVL BX, AX
	ANDL $2047, AX
	MOVBLZX (R8)(AX*1), AX
	IMULL R12, AX
	SHRL $8, AX

	// Select split or rng - (split + 1) and update value for a one.
	LEAL 1(AX), CX
	SUBL CX, R12
	TESTL $2048, BX
	CMOVLNE R12, AX
	MOVL $0, BX
	CMOVLEQ BX, CX
	ADDQ CX, R11

	MOVBLZX (R9)(AX*1), CX
	MOVBLZX (R10)(AX*1), R12
	SHLQ CX, R11
	ADDQ CX, R13
	INCQ DX
	CMPQ R13, $32
	JGT done
	CMPQ DX, DI
	JLT loop
done:
	MOVQ state+40(FP), AX
	MOVQ R11, (AX)
	MOVQ R12, 8(AX)
	MOVQ R13, 16(AX)
	MOVQ DX, ret+48(FP)
	RET
