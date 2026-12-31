#include "textflag.h"

// Las instrucciones vectoriales van codificadas, con lo que son al lado.

// func juntarTintasN(a, b *float32, n int, t *tablaJuntar, srgb *float32)
// Ver tinta.juntarPixeles: n píxeles, n > 0. Cada carril es un canal, con las cuentas de cubierto, fundirTintas y luzASRGB.
TEXT ·juntarTintasN(SB), NOSPLIT, $0-40
	MOVD a+0(FP), R0
	MOVD b+8(FP), R1
	MOVD n+16(FP), R2
	MOVD t+24(FP), R3
	MOVD srgb+32(FP), R4
	WORD $0x4F03F61F // fmov v31.4s, #1.0
	WORD $0x4F00E41E // movi v30.16b, #0
	WORD $0x4F00E41D // movi v29.16b, #0
	WORD $0x4F00E41C // movi v28.16b, #0
	WORD $0x4F00E41A // movi v26.16b, #0
	WORD $0x3DC0607B // ldr q27, [x3, #384]
otro:
	WORD $0x3DC00000 // ldr q0, [x0]
	WORD $0x3CC10421 // ldr q1, [x1], #16
	WORD $0x0E1C3C06 // mov w6, v0.s[3]
	WORD $0x710000DF // cmp w6, #0
	BLE sigue
	WORD $0x6EBD8C02 // cmeq v2.4s, v0.4s, v29.4s
	WORD $0x6EBC8C23 // cmeq v3.4s, v1.4s, v28.4s
	WORD $0x4E231C42 // and v2.16b, v2.16b, v3.16b
	WORD $0x6EB1A842 // uminv s2, v2.4s
	WORD $0x1E260047 // fmov w7, s2
	CBNZW R7, pone
	WORD $0x4EA01C1D // mov v29.16b, v0.16b
	WORD $0x4EA11C3C // mov v28.16b, v1.16b
	// Las tintas: lo que falta de cada una, sin su alfa.
	WORD $0x4E1C0402 // dup v2.4s, v0.s[3]
	WORD $0x6E22FC03 // fdiv v3.4s, v0.4s, v2.4s
	WORD $0x4EA3D7E3 // fsub v3.4s, v31.4s, v3.4s
	WORD $0x4E1C0424 // dup v4.4s, v1.s[3]
	WORD $0x6E24FC24 // fdiv v4.4s, v1.4s, v4.4s
	WORD $0x4EA4D7E4 // fsub v4.4s, v31.4s, v4.4s
	WORD $0x6E1C0483 // ins v3.s[3], v4.s[0]
	WORD $0x4E3EC463 // fmaxnm v3.4s, v3.4s, v30.4s
	WORD $0x4EBFC463 // fminnm v3.4s, v3.4s, v31.4s
	WORD $0x4E040468 // dup v8.4s, v3.s[0]
	WORD $0x4E0C0469 // dup v9.4s, v3.s[1]
	WORD $0x4E14046A // dup v10.4s, v3.s[2]
	WORD $0x4E1C046B // dup v11.4s, v3.s[3]
	// Lo que cubren.
	WORD $0xAD401464 // ldp q4, q5, [x3, #0]
	WORD $0x4EA8D7E6 // fsub v6.4s, v31.4s, v8.4s
	WORD $0x4EA8D4C7 // fsub v7.4s, v6.4s, v8.4s
	WORD $0x4E27CCA4 // fmla v4.4s, v5.4s, v7.4s
	WORD $0x6E28DCC6 // fmul v6.4s, v6.4s, v8.4s
	WORD $0x4E24CCC8 // fmla v8.4s, v6.4s, v4.4s
	WORD $0xAD411464 // ldp q4, q5, [x3, #32]
	WORD $0x4EA9D7E6 // fsub v6.4s, v31.4s, v9.4s
	WORD $0x4EA9D4C7 // fsub v7.4s, v6.4s, v9.4s
	WORD $0x4E27CCA4 // fmla v4.4s, v5.4s, v7.4s
	WORD $0x6E29DCC6 // fmul v6.4s, v6.4s, v9.4s
	WORD $0x4E24CCC9 // fmla v9.4s, v6.4s, v4.4s
	WORD $0xAD421464 // ldp q4, q5, [x3, #64]
	WORD $0x4EAAD7E6 // fsub v6.4s, v31.4s, v10.4s
	WORD $0x4EAAD4C7 // fsub v7.4s, v6.4s, v10.4s
	WORD $0x4E27CCA4 // fmla v4.4s, v5.4s, v7.4s
	WORD $0x6E2ADCC6 // fmul v6.4s, v6.4s, v10.4s
	WORD $0x4E24CCCA // fmla v10.4s, v6.4s, v4.4s
	WORD $0xAD431464 // ldp q4, q5, [x3, #96]
	WORD $0x4EABD7E6 // fsub v6.4s, v31.4s, v11.4s
	WORD $0x4EABD4C7 // fsub v7.4s, v6.4s, v11.4s
	WORD $0x4E27CCA4 // fmla v4.4s, v5.4s, v7.4s
	WORD $0x6E2BDCC6 // fmul v6.4s, v6.4s, v11.4s
	WORD $0x4E24CCCB // fmla v11.4s, v6.4s, v4.4s
	// Se funden, de la última a la primera.
	WORD $0x91020067 // add x7, x3, #128
	WORD $0x4CDF28F0 // ld1 {v16.4s, v17.4s, v18.4s, v19.4s}, [x7], #64
	WORD $0x4CDF28F4 // ld1 {v20.4s, v21.4s, v22.4s, v23.4s}, [x7], #64
	WORD $0x4CDF28E4 // ld1 {v4.4s, v5.4s, v6.4s, v7.4s}, [x7], #64
	WORD $0x4E2BCC90 // fmla v16.4s, v4.4s, v11.4s
	WORD $0x4E2BCCB1 // fmla v17.4s, v5.4s, v11.4s
	WORD $0x4E2BCCD2 // fmla v18.4s, v6.4s, v11.4s
	WORD $0x4E2BCCF3 // fmla v19.4s, v7.4s, v11.4s
	WORD $0x4C4028E4 // ld1 {v4.4s, v5.4s, v6.4s, v7.4s}, [x7]
	WORD $0x4E2BCC94 // fmla v20.4s, v4.4s, v11.4s
	WORD $0x4E2BCCB5 // fmla v21.4s, v5.4s, v11.4s
	WORD $0x4E2BCCD6 // fmla v22.4s, v6.4s, v11.4s
	WORD $0x4E2BCCF7 // fmla v23.4s, v7.4s, v11.4s
	WORD $0x4EB0D631 // fsub v17.4s, v17.4s, v16.4s
	WORD $0x4EB2D673 // fsub v19.4s, v19.4s, v18.4s
	WORD $0x4EB4D6B5 // fsub v21.4s, v21.4s, v20.4s
	WORD $0x4EB6D6F7 // fsub v23.4s, v23.4s, v22.4s
	WORD $0x4E2ACE30 // fmla v16.4s, v17.4s, v10.4s
	WORD $0x4E2ACE72 // fmla v18.4s, v19.4s, v10.4s
	WORD $0x4E2ACEB4 // fmla v20.4s, v21.4s, v10.4s
	WORD $0x4E2ACEF6 // fmla v22.4s, v23.4s, v10.4s
	WORD $0x4EB0D652 // fsub v18.4s, v18.4s, v16.4s
	WORD $0x4EB4D6D6 // fsub v22.4s, v22.4s, v20.4s
	WORD $0x4E29CE50 // fmla v16.4s, v18.4s, v9.4s
	WORD $0x4E29CED4 // fmla v20.4s, v22.4s, v9.4s
	WORD $0x4EB0D694 // fsub v20.4s, v20.4s, v16.4s
	WORD $0x4E28CE90 // fmla v16.4s, v20.4s, v8.4s
	// De luz a sRGB: la raíz y la tabla (ver luzASRGB).
	WORD $0x4E3EC610 // fmaxnm v16.4s, v16.4s, v30.4s
	WORD $0x4EBFC610 // fminnm v16.4s, v16.4s, v31.4s
	WORD $0x6EA1FA10 // fsqrt v16.4s, v16.4s
	WORD $0x6E3BDE10 // fmul v16.4s, v16.4s, v27.4s
	WORD $0x6EA1BA11 // fcvtzu v17.4s, v16.4s
	WORD $0x6E21DA32 // ucvtf v18.4s, v17.4s
	WORD $0x4EB2D610 // fsub v16.4s, v16.4s, v18.4s
	WORD $0x0E043E27 // mov w7, v17.s[0]
	WORD $0x0E0C3E28 // mov w8, v17.s[1]
	WORD $0x0E143E29 // mov w9, v17.s[2]
	WORD $0x8B070887 // add x7, x4, x7, lsl #2
	WORD $0x8B080888 // add x8, x4, x8, lsl #2
	WORD $0x8B090889 // add x9, x4, x9, lsl #2
	WORD $0xFD4000E4 // ldr d4, [x7]
	WORD $0xFD400105 // ldr d5, [x8]
	WORD $0xFD400126 // ldr d6, [x9]
	WORD $0x6E1804A4 // ins v4.d[1], v5.d[0]
	WORD $0x4E861892 // uzp1 v18.4s, v4.4s, v6.4s
	WORD $0x4E865893 // uzp2 v19.4s, v4.4s, v6.4s
	WORD $0x4EB2D673 // fsub v19.4s, v19.4s, v18.4s
	WORD $0x4E30CE72 // fmla v18.4s, v19.4s, v16.4s
	WORD $0x6E22DE5A // fmul v26.4s, v18.4s, v2.4s
	WORD $0x6E1C641A // ins v26.s[3], v0.s[3]
pone:
	WORD $0x3D80001A // str q26, [x0]
sigue:
	WORD $0x91004000 // add x0, x0, #16
	WORD $0xF1000442 // subs x2, x2, #1
	BNE otro
	RET

// func componerOpacoN(d, s, mk *float32, n int, alfa float32)
// 4n píxeles premultiplicados de s, por alfa y por mk (o nil), sobre d.
TEXT ·componerOpacoN(SB), NOSPLIT, $0-36
	MOVD d+0(FP), R0
	MOVD s+8(FP), R1
	MOVD mk+16(FP), R2
	MOVD n+24(FP), R3
	MOVW alfa+32(FP), R4
	WORD $0x4E040C90 // dup v16.4s, w4
	WORD $0x4F03F611 // fmov v17.4s, #1.0
	WORD $0x4EB01E12 // mov v18.16b, v16.16b
	CBZ R2, sin
con:
	WORD $0x3CC10452 // ldr q18, [x2], #16
	WORD $0x6E30DE52 // fmul v18.4s, v18.4s, v16.4s
sin:
	WORD $0x4CDF0820 // ld4 {v0.4s, v1.4s, v2.4s, v3.4s}, [x1], #64
	WORD $0x4C400804 // ld4 {v4.4s, v5.4s, v6.4s, v7.4s}, [x0]
	WORD $0x6E32DC63 // fmul v3.4s, v3.4s, v18.4s
	WORD $0x4EA3D634 // fsub v20.4s, v17.4s, v3.4s
	WORD $0x6E32DC00 // fmul v0.4s, v0.4s, v18.4s
	WORD $0x6E32DC21 // fmul v1.4s, v1.4s, v18.4s
	WORD $0x6E32DC42 // fmul v2.4s, v2.4s, v18.4s
	WORD $0x6E34DC84 // fmul v4.4s, v4.4s, v20.4s
	WORD $0x6E34DCA5 // fmul v5.4s, v5.4s, v20.4s
	WORD $0x6E34DCC6 // fmul v6.4s, v6.4s, v20.4s
	WORD $0x6E34DCE7 // fmul v7.4s, v7.4s, v20.4s
	WORD $0x4E24D400 // fadd v0.4s, v0.4s, v4.4s
	WORD $0x4E25D421 // fadd v1.4s, v1.4s, v5.4s
	WORD $0x4E26D442 // fadd v2.4s, v2.4s, v6.4s
	WORD $0x4E27D463 // fadd v3.4s, v3.4s, v7.4s
	WORD $0x4C9F0800 // st4 {v0.4s, v1.4s, v2.4s, v3.4s}, [x0], #64
	WORD $0xF1000463 // subs x3, x3, #1
	BEQ fin
	CBZ R2, sin
	B con
fin:
	RET
