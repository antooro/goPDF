#include "textflag.h"

// Las instrucciones vectoriales van codificadas, con lo que son al lado.

// func componerN(d, cv *float32, n int, s *[4]float32)
// n grupos de cuatro píxeles: el color s (r, g, b y opacidad) por la cobertura cv sobre d. Da los mismos bits que
// componerSolidaCob.
TEXT ·componerN(SB), NOSPLIT, $0-32
	MOVD d+0(FP), R0
	MOVD cv+8(FP), R1
	MOVD n+16(FP), R2
	MOVD s+24(FP), R3
	WORD $0x4DDFC874 // ld1r.4s { v20 }, [x3], #4
	WORD $0x4DDFC875 // ld1r.4s { v21 }, [x3], #4
	WORD $0x4DDFC876 // ld1r.4s { v22 }, [x3], #4
	WORD $0x4D40C877 // ld1r.4s { v23 }, [x3]
	WORD $0x4F03F618 // fmov.4s v24, #1.00000000
	WORD $0x4EB81F07 // mov.16b v7, v24
	WORD $0x4F000419 // movi.4s v25, #0x0
e0:
	WORD $0x3CC10430 // ldr q16, [x1], #0x10
	WORD $0x4E39F610 // fmax.4s v16, v16, v25
	WORD $0x6EB0A611 // umaxp.4s v17, v16, v16
	WORD $0x9E660224 // fmov x4, d17
	CBZ R4, e2
	WORD $0x6E37DE11 // fmul.4s v17, v16, v23
	WORD $0x6E38E632 // fcmge.4s v18, v17, v24
	WORD $0x6EB2AE53 // uminp.4s v19, v18, v18
	WORD $0x9E660264 // fmov x4, d19
	WORD $0xB100049F // cmn x4, #0x1
	BEQ e1
	WORD $0x4EB81F13 // mov.16b v19, v24
	WORD $0x4EB7CE13 // fmls.4s v19, v16, v23
	WORD $0x4E721E73 // bic.16b v19, v19, v18
	WORD $0x4EB8F631 // fmin.4s v17, v17, v24
	WORD $0x4C400800 // ld4.4s { v0, v1, v2, v3 }, [x0]
	WORD $0x6E31DE84 // fmul.4s v4, v20, v17
	WORD $0x6E31DEA5 // fmul.4s v5, v21, v17
	WORD $0x6E31DEC6 // fmul.4s v6, v22, v17
	WORD $0x4E33CC04 // fmla.4s v4, v0, v19
	WORD $0x4E33CC25 // fmla.4s v5, v1, v19
	WORD $0x4E33CC46 // fmla.4s v6, v2, v19
	WORD $0x4EB11E27 // mov.16b v7, v17
	WORD $0x4E33CC67 // fmla.4s v7, v3, v19
	WORD $0x4C9F0804 // st4.4s { v4, v5, v6, v7 }, [x0], #64
	WORD $0x4EB81F07 // mov.16b v7, v24
	WORD $0xF1000442 // subs x2, x2, #0x1
	BNE e0
	RET
e1:
	WORD $0x4EB41E84 // mov.16b v4, v20
	WORD $0x4EB51EA5 // mov.16b v5, v21
	WORD $0x4EB61EC6 // mov.16b v6, v22
	WORD $0x4C9F0804 // st4.4s { v4, v5, v6, v7 }, [x0], #64
	WORD $0xF1000442 // subs x2, x2, #0x1
	BNE e0
	RET
e2:
	WORD $0x91010000 // add x0, x0, #0x40
	WORD $0xF1000442 // subs x2, x2, #0x1
	BNE e0
	RET

// func integrarN(acc, o *float32, n int, parImpar int) (s float32)
// n grupos de cuatro: en o, la suma acumulada de acc desde cero pasada a cobertura. Devuelve la suma.
TEXT ·integrarN(SB), NOSPLIT, $0-36
	MOVD acc+0(FP), R0
	MOVD o+8(FP), R1
	MOVD n+16(FP), R2
	MOVD parImpar+24(FP), R3
	FMOVS ZR, F0
	WORD $0x4F03F618 // fmov.4s v24, #1.00000000
	WORD $0x4F03F41A // fmov.4s v26, #0.50000000
	WORD $0x4F00F41B // fmov.4s v27, #2.00000000
	WORD $0x4F000419 // movi.4s v25, #0x0
	WORD $0x4E040410 // dup.4s v16, v0[0]
	WORD $0x4F000406 // movi.4s v6, #0x0
	WORD $0x52800026 // mov w6, #0x1
e0:
	WORD $0x3CC10401 // ldr q1, [x0], #0x10
	WORD $0x6EA1A422 // umaxp.4s v2, v1, v1
	WORD $0x9E660044 // fmov x4, d2
	WORD $0xAA060084 // orr x4, x4, x6
	CBZ R4, e3
	WORD $0x52800006 // mov w6, #0x0
	WORD $0x6E016322 // ext.16b v2, v25, v1, #0xc
	WORD $0x4E22D421 // fadd.4s v1, v1, v2
	WORD $0x6E014322 // ext.16b v2, v25, v1, #0x8
	WORD $0x4E22D421 // fadd.4s v1, v1, v2
	WORD $0x4E30D421 // fadd.4s v1, v1, v16
	WORD $0x4E1C0430 // dup.4s v16, v1[3]
	WORD $0x4EA0F823 // fabs.4s v3, v1
	CBZ R3, e1
	WORD $0x6E3ADC64 // fmul.4s v4, v3, v26
	WORD $0x4E219884 // frintm.4s v4, v4
	WORD $0x4EBBCC83 // fmls.4s v3, v4, v27
	WORD $0x4EA3D764 // fsub.4s v4, v27, v3
	WORD $0x4EA4F463 // fmin.4s v3, v3, v4
	B e2
e1:
	WORD $0x4EB8F463 // fmin.4s v3, v3, v24
e2:
	WORD $0x3C810423 // str q3, [x1], #0x10
	WORD $0x4E1C0466 // dup.4s v6, v3[3]
	WORD $0xF1000442 // subs x2, x2, #0x1
	BNE e0
	B e4
e3:
	WORD $0x3C810426 // str q6, [x1], #0x10
	WORD $0xF1000442 // subs x2, x2, #0x1
	BNE e0
e4:
	FMOVS F16, s+32(FP)
	RET
