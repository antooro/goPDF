#include "textflag.h"

// Las instrucciones vectoriales que el ensamblador de Go no conoce van codificadas, con lo que son al lado.

// func sumarRGBN(p *byte, n int, acc *uint32)
// Suma en acc[0..2] n grupos de 16 píxeles de tres octetos.
TEXT ·sumarRGBN(SB), NOSPLIT, $0-24
	MOVD p+0(FP), R0
	MOVD n+8(FP), R1
	MOVD acc+16(FP), R2
	VEOR V16.B16, V16.B16, V16.B16
	VEOR V17.B16, V17.B16, V17.B16
	VEOR V18.B16, V18.B16, V18.B16
vuelta:
	VLD3.P 48(R0), [V0.B16, V1.B16, V2.B16]
	WORD   $0x6E202800 // UADDLP V0.8H, V0.16B
	WORD   $0x6E202821 // UADDLP V1.8H, V1.16B
	WORD   $0x6E202842 // UADDLP V2.8H, V2.16B
	WORD   $0x6E606810 // UADALP V16.4S, V0.8H
	WORD   $0x6E606831 // UADALP V17.4S, V1.8H
	WORD   $0x6E606852 // UADALP V18.4S, V2.8H
	SUBS   $1, R1
	BNE    vuelta
	VADDV  V16.S4, V16
	VADDV  V17.S4, V17
	VADDV  V18.S4, V18
	VMOV   V16.S[0], R3
	VMOV   V17.S[0], R4
	VMOV   V18.S[0], R5
	MOVW   (R2), R6
	MOVW   4(R2), R7
	MOVW   8(R2), R8
	ADDW   R3, R6, R6
	ADDW   R4, R7, R7
	ADDW   R5, R8, R8
	MOVW   R6, (R2)
	MOVW   R7, 4(R2)
	MOVW   R8, 8(R2)
	RET

// func sumarGrisN(p *byte, n int) uint32
// Suma n grupos de 32 octetos.
TEXT ·sumarGrisN(SB), NOSPLIT, $0-20
	MOVD p+0(FP), R0
	MOVD n+8(FP), R1
	VEOR V16.B16, V16.B16, V16.B16
	VEOR V17.B16, V17.B16, V17.B16
vuelta:
	VLD1.P 32(R0), [V0.B16, V1.B16]
	WORD   $0x6E202800 // UADDLP V0.8H, V0.16B
	WORD   $0x6E202821 // UADDLP V1.8H, V1.16B
	WORD   $0x6E606810 // UADALP V16.4S, V0.8H
	WORD   $0x6E606831 // UADALP V17.4S, V1.8H
	SUBS   $1, R1
	BNE    vuelta
	VADD   V17.S4, V16.S4, V16.S4
	VADDV  V16.S4, V16
	VMOV   V16.S[0], R3
	MOVW   R3, ret+16(FP)
	RET
