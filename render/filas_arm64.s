#include "textflag.h"

// Las instrucciones vectoriales van codificadas, con lo que son al lado.

// func componerFilaN(d, src, cv *float32, n int, alfa float32)
// 4n píxeles de src, con su alfa y la cobertura cv (o nil) por alfa, sobre d. Redondea como componerFilaNormal.
TEXT ·componerFilaN(SB), NOSPLIT, $0-36
	MOVD d+0(FP), R0
	MOVD src+8(FP), R1
	MOVD cv+16(FP), R2
	MOVD n+24(FP), R3
	MOVW alfa+32(FP), R4
	WORD $0x4E040C90 // dup.4s v16, w4
	WORD $0x4F03F611 // fmov.4s v17, #1.00000000
	WORD $0x4EB01E12 // mov.16b v18, v16
	CBZ R2, e1
e0:
	WORD $0x3CC10452 // ldr q18, [x2], #0x10
	WORD $0x6E30DE52 // fmul.4s v18, v18, v16
e1:
	WORD $0x4CDF0820 // ld4.4s { v0, v1, v2, v3 }, [x1], #64
	WORD $0x4C400804 // ld4.4s { v4, v5, v6, v7 }, [x0]
	WORD $0x6E23DE53 // fmul.4s v19, v18, v3
	WORD $0x4EB3D634 // fsub.4s v20, v17, v19
	WORD $0x6E33DC00 // fmul.4s v0, v0, v19
	WORD $0x6E33DC21 // fmul.4s v1, v1, v19
	WORD $0x6E33DC42 // fmul.4s v2, v2, v19
	WORD $0x6E34DC84 // fmul.4s v4, v4, v20
	WORD $0x6E34DCA5 // fmul.4s v5, v5, v20
	WORD $0x6E34DCC6 // fmul.4s v6, v6, v20
	WORD $0x6E34DCE7 // fmul.4s v7, v7, v20
	WORD $0x4E24D400 // fadd.4s v0, v0, v4
	WORD $0x4E25D421 // fadd.4s v1, v1, v5
	WORD $0x4E26D442 // fadd.4s v2, v2, v6
	WORD $0x4E27D663 // fadd.4s v3, v19, v7
	WORD $0x4C9F0800 // st4.4s { v0, v1, v2, v3 }, [x0], #64
	WORD $0xF1000463 // subs x3, x3, #0x1
	BEQ e2
	CBZ R2, e1
	B e0
e2:
	RET

// func haciaN(d, s *float32, n int, a float32)
// d += (s-d)·a, 4n píxeles.
TEXT ·haciaN(SB), NOSPLIT, $0-28
	MOVD d+0(FP), R0
	MOVD s+8(FP), R1
	MOVD n+16(FP), R2
	MOVW a+24(FP), R3
	WORD $0x4E040C70 // dup.4s v16, w3
e0:
	WORD $0xAD400400 // ldp q0, q1, [x0]
	WORD $0xAD410C02 // ldp q2, q3, [x0, #0x20]
	WORD $0xACC11424 // ldp q4, q5, [x1], #0x20
	WORD $0xACC11C26 // ldp q6, q7, [x1], #0x20
	WORD $0x4EA0D484 // fsub.4s v4, v4, v0
	WORD $0x4EA1D4A5 // fsub.4s v5, v5, v1
	WORD $0x4EA2D4C6 // fsub.4s v6, v6, v2
	WORD $0x4EA3D4E7 // fsub.4s v7, v7, v3
	WORD $0x6E30DC84 // fmul.4s v4, v4, v16
	WORD $0x4E24D400 // fadd.4s v0, v0, v4
	WORD $0x6E30DCA5 // fmul.4s v5, v5, v16
	WORD $0x4E25D421 // fadd.4s v1, v1, v5
	WORD $0x6E30DCC6 // fmul.4s v6, v6, v16
	WORD $0x4E26D442 // fadd.4s v2, v2, v6
	WORD $0x6E30DCE7 // fmul.4s v7, v7, v16
	WORD $0x4E27D463 // fadd.4s v3, v3, v7
	WORD $0xAC810400 // stp q0, q1, [x0], #0x20
	WORD $0xAC810C02 // stp q2, q3, [x0], #0x20
	WORD $0xF1000442 // subs x2, x2, #0x1
	BNE e0
	RET

// func componerPremulN(d, s *float32, n int)
// 4n píxeles de s, premultiplicados, sobre d. El alfa que pase de 1 se queda en 1.
TEXT ·componerPremulN(SB), NOSPLIT, $0-24
	MOVD d+0(FP), R0
	MOVD s+8(FP), R1
	MOVD n+16(FP), R2
	WORD $0x4F03F611 // fmov.4s v17, #1.00000000
e0:
	WORD $0x4CDF0820 // ld4.4s { v0, v1, v2, v3 }, [x1], #64
	WORD $0x4C400804 // ld4.4s { v4, v5, v6, v7 }, [x0]
	WORD $0x4EB1F463 // fmin.4s v3, v3, v17
	WORD $0x4EA3D634 // fsub.4s v20, v17, v3
	WORD $0x6E34DC84 // fmul.4s v4, v4, v20
	WORD $0x4E24D400 // fadd.4s v0, v0, v4
	WORD $0x6E34DCA5 // fmul.4s v5, v5, v20
	WORD $0x4E25D421 // fadd.4s v1, v1, v5
	WORD $0x6E34DCC6 // fmul.4s v6, v6, v20
	WORD $0x4E26D442 // fadd.4s v2, v2, v6
	WORD $0x6E34DCE7 // fmul.4s v7, v7, v20
	WORD $0x4E27D463 // fadd.4s v3, v3, v7
	WORD $0x4C9F0800 // st4.4s { v0, v1, v2, v3 }, [x0], #64
	WORD $0xF1000442 // subs x2, x2, #0x1
	BNE e0
	RET

// func sumarIgualN(d *float32, v *[4]float32, n int)
// Suma v a 4n píxeles.
TEXT ·sumarIgualN(SB), NOSPLIT, $0-24
	MOVD d+0(FP), R0
	MOVD v+8(FP), R1
	MOVD n+16(FP), R2
	WORD $0x3DC00030 // ldr q16, [x1]
e0:
	WORD $0xAD400400 // ldp q0, q1, [x0]
	WORD $0xAD410C02 // ldp q2, q3, [x0, #0x20]
	WORD $0x4E30D400 // fadd.4s v0, v0, v16
	WORD $0x4E30D421 // fadd.4s v1, v1, v16
	WORD $0x4E30D442 // fadd.4s v2, v2, v16
	WORD $0x4E30D463 // fadd.4s v3, v3, v16
	WORD $0xAC810400 // stp q0, q1, [x0], #0x20
	WORD $0xAC810C02 // stp q2, q3, [x0], #0x20
	WORD $0xF1000442 // subs x2, x2, #0x1
	BNE e0
	RET
