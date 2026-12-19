//go:build amd64 && !noasm

#include "textflag.h"

// func matchLengthSSE(a, b *uint32, limit int) int
TEXT ·matchLengthSSE(SB), NOSPLIT, $0-32
	MOVQ a+0(FP), SI
	MOVQ b+8(FP), DI
	MOVQ limit+16(FP), CX

	XORQ DX, DX

loop:
	MOVQ  CX, R8
	SUBQ  DX, R8
	CMPQ  R8, $4
	JLT   tail

	MOVOU    (SI)(DX*4), X0
	MOVOU    (DI)(DX*4), X1
	PCMPEQL  X1, X0
	PMOVMSKB X0, AX
	CMPL     AX, $0xffff
	JNE      diff

	ADDQ $4, DX
	JMP  loop

diff:
	NOTL AX
	BSFL AX, AX
	SHRL $2, AX
	ADDQ AX, DX
	MOVQ DX, ret+24(FP)
	RET

tail:
	CMPQ DX, CX
	JGE  done

	MOVL (SI)(DX*4), AX
	CMPL AX, (DI)(DX*4)
	JNE  done

	INCQ DX
	JMP  tail

done:
	MOVQ DX, ret+24(FP)
	RET

// func matchLengthAVX2(a, b *uint32, limit int) int
TEXT ·matchLengthAVX2(SB), NOSPLIT, $0-32
	MOVQ a+0(FP), SI
	MOVQ b+8(FP), DI
	MOVQ limit+16(FP), CX

	XORQ DX, DX

loop8:
	MOVQ CX, R8
	SUBQ DX, R8
	CMPQ R8, $8
	JLT  tail8

	VMOVDQU   (SI)(DX*4), Y0
	VMOVDQU   (DI)(DX*4), Y1
	VPCMPEQD  Y1, Y0, Y0
	VPMOVMSKB Y0, AX
	CMPL      AX, $-1
	JNE       diff8

	ADDQ $8, DX
	JMP  loop8

diff8:
	NOTL AX
	BSFL AX, AX
	SHRL $2, AX
	ADDQ AX, DX
	VZEROUPPER
	MOVQ DX, ret+24(FP)
	RET

tail8:
	VZEROUPPER

tailloop:
	CMPQ DX, CX
	JGE  done8

	MOVL (SI)(DX*4), AX
	CMPL AX, (DI)(DX*4)
	JNE  done8

	INCQ DX
	JMP  tailloop

done8:
	MOVQ DX, ret+24(FP)
	RET

// Probe position R15 against the current base (BX). Check the first
// pixel beyond the best match before comparing pairs. The final pixel
// is reserved by fillChainMatchesGo, so a pair load at limit-1 is safe.
#define MATCH_PAIRS(loop, diff, found, next) \
	LEAQ (SI)(R15*4), CX; \
	MOVL (BX)(R10*4), AX; \
	CMPL AX, (CX)(R10*4); \
	JNE next; \
	XORL AX, AX; \
loop: \
	MOVQ (BX)(AX*4), DX; \
	XORQ (CX)(AX*4), DX; \
	JNZ diff; \
	ADDQ $2, AX; \
	CMPQ AX, R9; \
	JLT loop; \
	MOVQ R9, AX; \
	JMP found; \
diff: \
	CMPL DX, $1; \
	ADCQ $0, AX; \
found: \
	CMPQ AX, R10; \
	JLE next; \
	MOVQ AX, R10; \
	MOVQ R8, R11; \
	SUBQ R15, R11

// func fillChainMatchesAsm(argb, chain *uint32, size, xsize, window, iterMax, lowEffort int)
TEXT ·fillChainMatchesAsm(SB), NOSPLIT, $0-56
	MOVQ argb+0(FP), SI
	MOVQ chain+8(FP), DI
	MOVQ size+16(FP), R8
	SUBQ $2, R8
base:
	TESTQ R8, R8
	JLE done
	LEAQ (SI)(R8*4), BX
	MOVQ size+16(FP), R9
	DECQ R9
	SUBQ R8, R9
	MOVQ $4095, AX
	CMPQ R9, AX
	CMOVQGT AX, R9
	XORL R10, R10 // best length
	XORL R11, R11 // best distance
	MOVQ R8, R12
	SUBQ window+32(FP), R12
	CMOVQLT R10, R12
	MOVQ iterMax+40(FP), R13
	CMPQ lowEffort+48(FP), $0
	JNE chain
	MOVQ R8, R15
	SUBQ xsize+24(FP), R15
	JLT left
	DECQ R13
	MATCH_PAIRS(rowLoop, rowDiff, rowFound, left)
left:
	LEAQ -1(R8), R15
	DECQ R13
	MATCH_PAIRS(leftLoop, leftDiff, leftFound, check)
check:
	CMPQ R10, $4095
	JE propagate
chain:
	MOVLQSX (DI)(R8*4), R15
probe:
	CMPQ R15, R12
	JLT propagate
	DECQ R13
	JZ propagate
	MATCH_PAIRS(pairLoop, pairDiff, pairFound, next)
	CMPQ R10, R9
	JGE propagate
	CMPQ R10, $256
	JGE propagate
next:
	MOVLQSX (DI)(R15*4), R15
	JMP probe

propagate:
	MOVQ R8, R12 // last base before length saturated
store:
	MOVL R11, AX
	SHLL $12, AX
	ORL R10, AX
	MOVL AX, (DI)(R8*4)
	DECQ R8
	TESTQ R11, R11
	JZ base
	MOVQ R8, AX
	SUBQ R11, AX
	JLT base
	MOVL (SI)(AX*4), DX
	CMPL DX, (SI)(R8*4)
	JNE base
	CMPQ R10, $4095
	JE saturated
	INCQ R10
	JMP propagate
saturated:
	CMPQ R11, $1
	JE store
	LEAQ 4095(R8), AX
	CMPQ AX, R12
	JLT base
	JMP store
done:
	RET
