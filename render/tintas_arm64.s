#include "textflag.h"

// func fundirTintasN(rgb *byte, cmyk *byte, n int, t *tablasTintas, luz *[pasosLuz + 1]byte)
// Ver convertirTintas. n píxeles, n > 0. Cada carril es un canal: la misma cuenta que fundirTintas.
TEXT ·fundirTintasN(SB), NOSPLIT, $0-40
	MOVD rgb+0(FP), R0
	MOVD cmyk+8(FP), R1
	MOVD n+16(FP), R2
	MOVD t+24(FP), R3
	MOVD luz+32(FP), R4

	// Las bases (V16-V23) y las diferencias con negro (V24-V31), y los pasos de la tabla de luz.
	VLD1.P 64(R3), [V16.S4, V17.S4, V18.S4, V19.S4]
	VLD1.P 64(R3), [V20.S4, V21.S4, V22.S4, V23.S4]
	VLD1.P 64(R3), [V24.S4, V25.S4, V26.S4, V27.S4]
	VLD1.P 64(R3), [V28.S4, V29.S4, V30.S4, V31.S4]
	VLD1.P 16(R3), [V12.S4]
	VLD1.P 16(R3), [V14.S4]
	VEOR   V13.B16, V13.B16, V13.B16

	// Lo que cubre cada tinta: 256 x 16 octetos por tinta.
	ADD $4096, R3, R5
	ADD $8192, R3, R6
	ADD $12288, R3, R7

pixel:
	MOVWU.P 4(R1), R8
	UBFIZ   $4, R8, $8, R9
	UBFX    $8, R8, $8, R10
	UBFX    $16, R8, $8, R11
	LSR     $24, R8, R12
	ADD     R9, R3, R9
	ADD     R10<<4, R5, R10
	ADD     R11<<4, R6, R11
	ADD     R12<<4, R7, R12
	VLD1    (R9), [V8.S4]
	VLD1    (R10), [V9.S4]
	VLD1    (R11), [V10.S4]
	VLD1    (R12), [V11.S4]

	// Negro.
	VMOV  V16.B16, V0.B16
	VMOV  V17.B16, V1.B16
	VMOV  V18.B16, V2.B16
	VMOV  V19.B16, V3.B16
	VMOV  V20.B16, V4.B16
	VMOV  V21.B16, V5.B16
	VMOV  V22.B16, V6.B16
	VMOV  V23.B16, V7.B16
	VFMLA V11.S4, V24.S4, V0.S4
	VFMLA V11.S4, V25.S4, V1.S4
	VFMLA V11.S4, V26.S4, V2.S4
	VFMLA V11.S4, V27.S4, V3.S4
	VFMLA V11.S4, V28.S4, V4.S4
	VFMLA V11.S4, V29.S4, V5.S4
	VFMLA V11.S4, V30.S4, V6.S4
	VFMLA V11.S4, V31.S4, V7.S4

	// Amarillo.
	WORD  $0x4EA0D421 // FSUB V1.4S, V1.4S, V0.4S
	WORD  $0x4EA2D463 // FSUB V3.4S, V3.4S, V2.4S
	WORD  $0x4EA4D4A5 // FSUB V5.4S, V5.4S, V4.4S
	WORD  $0x4EA6D4E7 // FSUB V7.4S, V7.4S, V6.4S
	VFMLA V10.S4, V1.S4, V0.S4
	VFMLA V10.S4, V3.S4, V2.S4
	VFMLA V10.S4, V5.S4, V4.S4
	VFMLA V10.S4, V7.S4, V6.S4

	// Magenta.
	WORD  $0x4EA0D442 // FSUB V2.4S, V2.4S, V0.4S
	WORD  $0x4EA4D4C6 // FSUB V6.4S, V6.4S, V4.4S
	VFMLA V9.S4, V2.S4, V0.S4
	VFMLA V9.S4, V6.S4, V4.S4

	// Cian.
	WORD  $0x4EA0D484 // FSUB V4.4S, V4.4S, V0.4S
	VFMLA V8.S4, V4.S4, V0.S4

	// De luz a octeto, por la raíz.
	WORD  $0x4E2DF400 // FMAX V0.4S, V0.4S, V13.4S
	WORD  $0x4EAEF400 // FMIN V0.4S, V0.4S, V14.4S
	WORD  $0x6EA1F800 // FSQRT V0.4S, V0.4S
	WORD  $0x6E2CDC00 // FMUL V0.4S, V0.4S, V12.4S
	WORD  $0x6E21A800 // FCVTNU V0.4S, V0.4S
	VMOV  V0.D[0], R8
	VMOV  V0.S[2], R10
	LSR   $32, R8, R9
	MOVWU R8, R8
	MOVBU (R4)(R8), R8
	MOVBU (R4)(R9), R9
	MOVBU (R4)(R10), R10
	MOVB  R8, (R0)
	MOVB  R9, 1(R0)
	MOVB  R10, 2(R0)
	ADD   $3, R0
	SUBS  $1, R2
	BNE   pixel
	RET
