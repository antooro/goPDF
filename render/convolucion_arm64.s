#include "textflag.h"

// func convolucionN(o *float32, n int, src *float32, tomas *toma, nt int)
// Ver convolucionar. n grupos de cuatro píxeles; n y nt > 0.
TEXT ·convolucionN(SB), NOSPLIT, $0-40
	MOVD o+0(FP), R0
	MOVD n+8(FP), R1
	MOVD src+16(FP), R2
	MOVD tomas+24(FP), R3
	MOVD nt+32(FP), R4

grupo:
	VEOR V0.B16, V0.B16, V0.B16
	VEOR V1.B16, V1.B16, V1.B16
	VEOR V2.B16, V2.B16, V2.B16
	VEOR V3.B16, V3.B16, V3.B16
	MOVD R3, R5
	MOVD R4, R6

sumando:
	MOVD  (R5), R7
	ADD   $8, R5, R8
	VLD1R (R8), [V16.S4]
	ADD   R7, R2, R9
	VLD1  (R9), [V4.S4, V5.S4, V6.S4, V7.S4]
	VFMLA V16.S4, V4.S4, V0.S4
	VFMLA V16.S4, V5.S4, V1.S4
	VFMLA V16.S4, V6.S4, V2.S4
	VFMLA V16.S4, V7.S4, V3.S4
	ADD   $16, R5
	SUBS  $1, R6
	BNE   sumando
	VEOR  V16.B16, V16.B16, V16.B16
	WORD  $0x4E30F400 // FMAX V0.4S, V0.4S, V16.4S (V16 a cero)
	WORD  $0x4E30F421 // FMAX V1.4S, V1.4S, V16.4S
	WORD  $0x4E30F442 // FMAX V2.4S, V2.4S, V16.4S
	WORD  $0x4E30F463 // FMAX V3.4S, V3.4S, V16.4S
	VST1.P [V0.S4, V1.S4, V2.S4, V3.S4], 64(R0)
	ADD   $64, R2
	SUBS  $1, R1
	BNE   grupo
	RET
