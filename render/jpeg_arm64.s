#include "textflag.h"

// Partes vectoriales del lector de JPEG (jpeg.go). Las instrucciones que el ensamblador de Go no conoce van codificadas,
// con lo que son al lado.

DATA ·constIdct+0(SB)/4, $70936
DATA ·constIdct+4(SB)/4, $171254
DATA ·constIdct+8(SB)/4, $181
DATA ·constIdct+12(SB)/4, $3406
DATA ·constIdct+16(SB)/4, $2276
DATA ·constIdct+20(SB)/4, $4017
DATA ·constIdct+24(SB)/4, $799
DATA ·constIdct+28(SB)/4, $1108
DATA ·constIdct+32(SB)/4, $2676
DATA ·constIdct+36(SB)/4, $11585
DATA ·constIdct+40(SB)/4, $524288
DATA ·constIdct+44(SB)/4, $0
GLOBL ·constIdct(SB), RODATA|NOPTR, $48

// func idctN(coef *int16, q *int32, dst *byte, paso int)
// Transformada inversa de un bloque, con coef y q por columnas.
TEXT ·idctN(SB), NOSPLIT, $0-32
	MOVD coef+0(FP), R0
	MOVD q+8(FP), R1
	MOVD dst+16(FP), R2
	MOVD paso+24(FP), R3
	MOVD $·constIdct(SB), R4
	WORD $0x4C406898 // ld1.4s { v24, v25, v26 }, [x4]
	WORD $0x4CDF2410 // ld1.8h { v16, v17, v18, v19 }, [x0], #64
	WORD $0x4C402414 // ld1.8h { v20, v21, v22, v23 }, [x0]
	WORD $0x4F10A608 // sshll2.4s v8, v16, #0x0
	WORD $0x0F10A600 // sshll.4s v0, v16, #0x0
	WORD $0x4F10A629 // sshll2.4s v9, v17, #0x0
	WORD $0x0F10A621 // sshll.4s v1, v17, #0x0
	WORD $0x4F10A64A // sshll2.4s v10, v18, #0x0
	WORD $0x0F10A642 // sshll.4s v2, v18, #0x0
	WORD $0x4F10A66B // sshll2.4s v11, v19, #0x0
	WORD $0x0F10A663 // sshll.4s v3, v19, #0x0
	WORD $0x4F10A68C // sshll2.4s v12, v20, #0x0
	WORD $0x0F10A684 // sshll.4s v4, v20, #0x0
	WORD $0x4F10A6AD // sshll2.4s v13, v21, #0x0
	WORD $0x0F10A6A5 // sshll.4s v5, v21, #0x0
	WORD $0x4F10A6CE // sshll2.4s v14, v22, #0x0
	WORD $0x0F10A6C6 // sshll.4s v6, v22, #0x0
	WORD $0x4F10A6EF // sshll2.4s v15, v23, #0x0
	WORD $0x0F10A6E7 // sshll.4s v7, v23, #0x0
	WORD $0x4CDF2830 // ld1.4s { v16, v17, v18, v19 }, [x1], #64
	WORD $0x4CDF2834 // ld1.4s { v20, v21, v22, v23 }, [x1], #64
	WORD $0x4EB09C00 // mul.4s v0, v0, v16
	WORD $0x4EB19D08 // mul.4s v8, v8, v17
	WORD $0x4EB29C21 // mul.4s v1, v1, v18
	WORD $0x4EB39D29 // mul.4s v9, v9, v19
	WORD $0x4EB49C42 // mul.4s v2, v2, v20
	WORD $0x4EB59D4A // mul.4s v10, v10, v21
	WORD $0x4EB69C63 // mul.4s v3, v3, v22
	WORD $0x4EB79D6B // mul.4s v11, v11, v23
	WORD $0x4CDF2830 // ld1.4s { v16, v17, v18, v19 }, [x1], #64
	WORD $0x4CDF2834 // ld1.4s { v20, v21, v22, v23 }, [x1], #64
	WORD $0x4EB09C84 // mul.4s v4, v4, v16
	WORD $0x4EB19D8C // mul.4s v12, v12, v17
	WORD $0x4EB29CA5 // mul.4s v5, v5, v18
	WORD $0x4EB39DAD // mul.4s v13, v13, v19
	WORD $0x4EB49CC6 // mul.4s v6, v6, v20
	WORD $0x4EB59DCE // mul.4s v14, v14, v21
	WORD $0x4EB69CE7 // mul.4s v7, v7, v22
	WORD $0x4EB79DEF // mul.4s v15, v15, v23
	WORD $0x4F315400 // shl.4s v0, v0, #0x11
	WORD $0x4F315484 // shl.4s v4, v4, #0x11
	WORD $0x6EA48410 // sub.4s v16, v0, v4
	WORD $0x4EA48400 // add.4s v0, v0, v4
	WORD $0x4F988051 // mul.4s v17, v2, v24[0]
	WORD $0x4F9880D2 // mul.4s v18, v6, v24[0]
	WORD $0x6FB840D1 // mls.4s v17, v6, v24[1]
	WORD $0x6FB80052 // mla.4s v18, v2, v24[1]
	WORD $0x6EB18613 // sub.4s v19, v16, v17
	WORD $0x4EB18610 // add.4s v16, v16, v17
	WORD $0x6EB28414 // sub.4s v20, v0, v18
	WORD $0x4EB28400 // add.4s v0, v0, v18
	WORD $0x4F2754E7 // shl.4s v7, v7, #0x7
	WORD $0x4F275421 // shl.4s v1, v1, #0x7
	WORD $0x6EA78435 // sub.4s v21, v1, v7
	WORD $0x4EA78421 // add.4s v1, v1, v7
	WORD $0x4F9888A5 // mul.4s v5, v5, v24[2]
	WORD $0x4F988863 // mul.4s v3, v3, v24[2]
	WORD $0x6EA38436 // sub.4s v22, v1, v3
	WORD $0x4EA38421 // add.4s v1, v1, v3
	WORD $0x6EA586B7 // sub.4s v23, v21, v5
	WORD $0x4EA586B5 // add.4s v21, v21, v5
	WORD $0x4F3E06B5 // sshr.4s v21, v21, #0x2
	WORD $0x4F3E0421 // sshr.4s v1, v1, #0x2
	WORD $0x4F3E06D6 // sshr.4s v22, v22, #0x2
	WORD $0x4F3E06F7 // sshr.4s v23, v23, #0x2
	WORD $0x4FB88ABB // mul.4s v27, v21, v24[3]
	WORD $0x4FB8883C // mul.4s v28, v1, v24[3]
	WORD $0x6F99403B // mls.4s v27, v1, v25[0]
	WORD $0x6F9902BC // mla.4s v28, v21, v25[0]
	WORD $0x4FB982DD // mul.4s v29, v22, v25[1]
	WORD $0x4FB982FE // mul.4s v30, v23, v25[1]
	WORD $0x6F994AFD // mls.4s v29, v23, v25[2]
	WORD $0x6F990ADE // mla.4s v30, v22, v25[2]
	WORD $0x6EBC841F // sub.4s v31, v0, v28
	WORD $0x4EBC8400 // add.4s v0, v0, v28
	WORD $0x6EBE8604 // sub.4s v4, v16, v30
	WORD $0x4EBE8610 // add.4s v16, v16, v30
	WORD $0x6EBD8662 // sub.4s v2, v19, v29
	WORD $0x4EBD8673 // add.4s v19, v19, v29
	WORD $0x6EBB8686 // sub.4s v6, v20, v27
	WORD $0x4EBB8694 // add.4s v20, v20, v27
	WORD $0x4F315508 // shl.4s v8, v8, #0x11
	WORD $0x4F31558C // shl.4s v12, v12, #0x11
	WORD $0x6EAC8511 // sub.4s v17, v8, v12
	WORD $0x4EAC8508 // add.4s v8, v8, v12
	WORD $0x4F988152 // mul.4s v18, v10, v24[0]
	WORD $0x4F9881C7 // mul.4s v7, v14, v24[0]
	WORD $0x6FB841D2 // mls.4s v18, v14, v24[1]
	WORD $0x6FB80147 // mla.4s v7, v10, v24[1]
	WORD $0x6EB28623 // sub.4s v3, v17, v18
	WORD $0x4EB28631 // add.4s v17, v17, v18
	WORD $0x6EA78505 // sub.4s v5, v8, v7
	WORD $0x4EA78508 // add.4s v8, v8, v7
	WORD $0x4F2755EF // shl.4s v15, v15, #0x7
	WORD $0x4F275529 // shl.4s v9, v9, #0x7
	WORD $0x6EAF8535 // sub.4s v21, v9, v15
	WORD $0x4EAF8529 // add.4s v9, v9, v15
	WORD $0x4F9889AD // mul.4s v13, v13, v24[2]
	WORD $0x4F98896B // mul.4s v11, v11, v24[2]
	WORD $0x6EAB8521 // sub.4s v1, v9, v11
	WORD $0x4EAB8529 // add.4s v9, v9, v11
	WORD $0x6EAD86B6 // sub.4s v22, v21, v13
	WORD $0x4EAD86B5 // add.4s v21, v21, v13
	WORD $0x4F3E06B5 // sshr.4s v21, v21, #0x2
	WORD $0x4F3E0529 // sshr.4s v9, v9, #0x2
	WORD $0x4F3E0421 // sshr.4s v1, v1, #0x2
	WORD $0x4F3E06D6 // sshr.4s v22, v22, #0x2
	WORD $0x4FB88AB7 // mul.4s v23, v21, v24[3]
	WORD $0x4FB8893C // mul.4s v28, v9, v24[3]
	WORD $0x6F994137 // mls.4s v23, v9, v25[0]
	WORD $0x6F9902BC // mla.4s v28, v21, v25[0]
	WORD $0x4FB9803E // mul.4s v30, v1, v25[1]
	WORD $0x4FB982DD // mul.4s v29, v22, v25[1]
	WORD $0x6F994ADE // mls.4s v30, v22, v25[2]
	WORD $0x6F99083D // mla.4s v29, v1, v25[2]
	WORD $0x6EBC851B // sub.4s v27, v8, v28
	WORD $0x4EBC8508 // add.4s v8, v8, v28
	WORD $0x6EBD862C // sub.4s v12, v17, v29
	WORD $0x4EBD8631 // add.4s v17, v17, v29
	WORD $0x6EBE846A // sub.4s v10, v3, v30
	WORD $0x4EBE8463 // add.4s v3, v3, v30
	WORD $0x6EB784AE // sub.4s v14, v5, v23
	WORD $0x4EB784A5 // add.4s v5, v5, v23
	WORD $0x4E902812 // trn1.4s v18, v0, v16
	WORD $0x4E906807 // trn2.4s v7, v0, v16
	WORD $0x4E942A6F // trn1.4s v15, v19, v20
	WORD $0x4E946A6B // trn2.4s v11, v19, v20
	WORD $0x4ECF2A40 // trn1.2d v0, v18, v15
	WORD $0x4ECB28F0 // trn1.2d v16, v7, v11
	WORD $0x4ECF6A53 // trn2.2d v19, v18, v15
	WORD $0x4ECB68F4 // trn2.2d v20, v7, v11
	WORD $0x4E8228D2 // trn1.4s v18, v6, v2
	WORD $0x4E8268C7 // trn2.4s v7, v6, v2
	WORD $0x4E9F288F // trn1.4s v15, v4, v31
	WORD $0x4E9F688B // trn2.4s v11, v4, v31
	WORD $0x4ECF2A46 // trn1.2d v6, v18, v15
	WORD $0x4ECB28E2 // trn1.2d v2, v7, v11
	WORD $0x4ECF6A44 // trn2.2d v4, v18, v15
	WORD $0x4ECB68FF // trn2.2d v31, v7, v11
	WORD $0x4E912912 // trn1.4s v18, v8, v17
	WORD $0x4E916907 // trn2.4s v7, v8, v17
	WORD $0x4E85286F // trn1.4s v15, v3, v5
	WORD $0x4E85686B // trn2.4s v11, v3, v5
	WORD $0x4ECF2A48 // trn1.2d v8, v18, v15
	WORD $0x4ECB28F1 // trn1.2d v17, v7, v11
	WORD $0x4ECF6A43 // trn2.2d v3, v18, v15
	WORD $0x4ECB68E5 // trn2.2d v5, v7, v11
	WORD $0x4E8A29D2 // trn1.4s v18, v14, v10
	WORD $0x4E8A69C7 // trn2.4s v7, v14, v10
	WORD $0x4E9B298F // trn1.4s v15, v12, v27
	WORD $0x4E9B698B // trn2.4s v11, v12, v27
	WORD $0x4ECF2A4E // trn1.2d v14, v18, v15
	WORD $0x4ECB28EA // trn1.2d v10, v7, v11
	WORD $0x4ECF6A4C // trn2.2d v12, v18, v15
	WORD $0x4ECB68FB // trn2.2d v27, v7, v11
	WORD $0x4E140757 // dup.4s v23, v26[2]
	WORD $0x4EB78400 // add.4s v0, v0, v23
	WORD $0x6EA88412 // sub.4s v18, v0, v8
	WORD $0x4EA88400 // add.4s v0, v0, v8
	WORD $0x4F3E0400 // sshr.4s v0, v0, #0x2
	WORD $0x4F3E0652 // sshr.4s v18, v18, #0x2
	WORD $0x4F330673 // sshr.4s v19, v19, #0xd
	WORD $0x4F330463 // sshr.4s v3, v3, #0xd
	WORD $0x4FB98A67 // mul.4s v7, v19, v25[3]
	WORD $0x4FB9886F // mul.4s v15, v3, v25[3]
	WORD $0x6F9A4067 // mls.4s v7, v3, v26[0]
	WORD $0x6F9A026F // mla.4s v15, v19, v26[0]
	WORD $0x6EA7864B // sub.4s v11, v18, v7
	WORD $0x4EA78652 // add.4s v18, v18, v7
	WORD $0x6EAF840D // sub.4s v13, v0, v15
	WORD $0x4EAF8400 // add.4s v0, v0, v15
	WORD $0x6EA58615 // sub.4s v21, v16, v5
	WORD $0x4EA58610 // add.4s v16, v16, v5
	WORD $0x4F330694 // sshr.4s v20, v20, #0xd
	WORD $0x4F330631 // sshr.4s v17, v17, #0xd
	WORD $0x4FBA8294 // mul.4s v20, v20, v26[1]
	WORD $0x4FBA8231 // mul.4s v17, v17, v26[1]
	WORD $0x6EB48609 // sub.4s v9, v16, v20
	WORD $0x4EB48610 // add.4s v16, v16, v20
	WORD $0x6EB186A1 // sub.4s v1, v21, v17
	WORD $0x4EB186B5 // add.4s v21, v21, v17
	WORD $0x4F3206B5 // sshr.4s v21, v21, #0xe
	WORD $0x4F320610 // sshr.4s v16, v16, #0xe
	WORD $0x4F320529 // sshr.4s v9, v9, #0xe
	WORD $0x4F320421 // sshr.4s v1, v1, #0xe
	WORD $0x4FB88AB6 // mul.4s v22, v21, v24[3]
	WORD $0x4FB88A1C // mul.4s v28, v16, v24[3]
	WORD $0x6F994216 // mls.4s v22, v16, v25[0]
	WORD $0x6F9902BC // mla.4s v28, v21, v25[0]
	WORD $0x4FB9813D // mul.4s v29, v9, v25[1]
	WORD $0x4FB9803E // mul.4s v30, v1, v25[1]
	WORD $0x6F99483D // mls.4s v29, v1, v25[2]
	WORD $0x6F99093E // mla.4s v30, v9, v25[2]
	WORD $0x6EBC8408 // sub.4s v8, v0, v28
	WORD $0x4EBC8400 // add.4s v0, v0, v28
	WORD $0x6EBE8653 // sub.4s v19, v18, v30
	WORD $0x4EBE8652 // add.4s v18, v18, v30
	WORD $0x6EBD8563 // sub.4s v3, v11, v29
	WORD $0x4EBD856B // add.4s v11, v11, v29
	WORD $0x6EB685A7 // sub.4s v7, v13, v22
	WORD $0x4EB685AD // add.4s v13, v13, v22
	WORD $0x4F2E0400 // sshr.4s v0, v0, #0x12
	WORD $0x4F2E0652 // sshr.4s v18, v18, #0x12
	WORD $0x4F2E056B // sshr.4s v11, v11, #0x12
	WORD $0x4F2E05AD // sshr.4s v13, v13, #0x12
	WORD $0x4F2E04E7 // sshr.4s v7, v7, #0x12
	WORD $0x4F2E0463 // sshr.4s v3, v3, #0x12
	WORD $0x4F2E0673 // sshr.4s v19, v19, #0x12
	WORD $0x4F2E0508 // sshr.4s v8, v8, #0x12
	WORD $0x4EB784C6 // add.4s v6, v6, v23
	WORD $0x6EAE84CF // sub.4s v15, v6, v14
	WORD $0x4EAE84C6 // add.4s v6, v6, v14
	WORD $0x4F3E04C6 // sshr.4s v6, v6, #0x2
	WORD $0x4F3E05EF // sshr.4s v15, v15, #0x2
	WORD $0x4F330484 // sshr.4s v4, v4, #0xd
	WORD $0x4F33058C // sshr.4s v12, v12, #0xd
	WORD $0x4FB98885 // mul.4s v5, v4, v25[3]
	WORD $0x4FB98994 // mul.4s v20, v12, v25[3]
	WORD $0x6F9A4185 // mls.4s v5, v12, v26[0]
	WORD $0x6F9A0094 // mla.4s v20, v4, v26[0]
	WORD $0x6EA585F1 // sub.4s v17, v15, v5
	WORD $0x4EA585EF // add.4s v15, v15, v5
	WORD $0x6EB484D5 // sub.4s v21, v6, v20
	WORD $0x4EB484C6 // add.4s v6, v6, v20
	WORD $0x6EBB8450 // sub.4s v16, v2, v27
	WORD $0x4EBB8442 // add.4s v2, v2, v27
	WORD $0x4F3307FF // sshr.4s v31, v31, #0xd
	WORD $0x4F33054A // sshr.4s v10, v10, #0xd
	WORD $0x4FBA83FF // mul.4s v31, v31, v26[1]
	WORD $0x4FBA814A // mul.4s v10, v10, v26[1]
	WORD $0x6EBF8449 // sub.4s v9, v2, v31
	WORD $0x4EBF8442 // add.4s v2, v2, v31
	WORD $0x6EAA8601 // sub.4s v1, v16, v10
	WORD $0x4EAA8610 // add.4s v16, v16, v10
	WORD $0x4F320610 // sshr.4s v16, v16, #0xe
	WORD $0x4F320442 // sshr.4s v2, v2, #0xe
	WORD $0x4F320529 // sshr.4s v9, v9, #0xe
	WORD $0x4F320421 // sshr.4s v1, v1, #0xe
	WORD $0x4FB88A1C // mul.4s v28, v16, v24[3]
	WORD $0x4FB8885E // mul.4s v30, v2, v24[3]
	WORD $0x6F99405C // mls.4s v28, v2, v25[0]
	WORD $0x6F99021E // mla.4s v30, v16, v25[0]
	WORD $0x4FB9813D // mul.4s v29, v9, v25[1]
	WORD $0x4FB98036 // mul.4s v22, v1, v25[1]
	WORD $0x6F99483D // mls.4s v29, v1, v25[2]
	WORD $0x6F990936 // mla.4s v22, v9, v25[2]
	WORD $0x6EBE84CE // sub.4s v14, v6, v30
	WORD $0x4EBE84C6 // add.4s v6, v6, v30
	WORD $0x6EB685E4 // sub.4s v4, v15, v22
	WORD $0x4EB685EF // add.4s v15, v15, v22
	WORD $0x6EBD862C // sub.4s v12, v17, v29
	WORD $0x4EBD8631 // add.4s v17, v17, v29
	WORD $0x6EBC86A5 // sub.4s v5, v21, v28
	WORD $0x4EBC86B5 // add.4s v21, v21, v28
	WORD $0x4F2E04C6 // sshr.4s v6, v6, #0x12
	WORD $0x4F2E05EF // sshr.4s v15, v15, #0x12
	WORD $0x4F2E0631 // sshr.4s v17, v17, #0x12
	WORD $0x4F2E06B5 // sshr.4s v21, v21, #0x12
	WORD $0x4F2E04A5 // sshr.4s v5, v5, #0x12
	WORD $0x4F2E058C // sshr.4s v12, v12, #0x12
	WORD $0x4F2E0484 // sshr.4s v4, v4, #0x12
	WORD $0x4F2E05CE // sshr.4s v14, v14, #0x12
	WORD $0x4F048417 // movi.8h v23, #0x80
	WORD $0x0E612800 // xtn.4h v0, v0
	WORD $0x4E6128C0 // xtn2.8h v0, v6
	WORD $0x4E778400 // add.8h v0, v0, v23
	WORD $0x2E212800 // sqxtun.8b v0, v0
	WORD $0x0C837040 // st1.8b { v0 }, [x2], x3
	WORD $0x0E612A52 // xtn.4h v18, v18
	WORD $0x4E6129F2 // xtn2.8h v18, v15
	WORD $0x4E778652 // add.8h v18, v18, v23
	WORD $0x2E212A52 // sqxtun.8b v18, v18
	WORD $0x0C837052 // st1.8b { v18 }, [x2], x3
	WORD $0x0E61296B // xtn.4h v11, v11
	WORD $0x4E612A2B // xtn2.8h v11, v17
	WORD $0x4E77856B // add.8h v11, v11, v23
	WORD $0x2E21296B // sqxtun.8b v11, v11
	WORD $0x0C83704B // st1.8b { v11 }, [x2], x3
	WORD $0x0E6129AD // xtn.4h v13, v13
	WORD $0x4E612AAD // xtn2.8h v13, v21
	WORD $0x4E7785AD // add.8h v13, v13, v23
	WORD $0x2E2129AD // sqxtun.8b v13, v13
	WORD $0x0C83704D // st1.8b { v13 }, [x2], x3
	WORD $0x0E6128E7 // xtn.4h v7, v7
	WORD $0x4E6128A7 // xtn2.8h v7, v5
	WORD $0x4E7784E7 // add.8h v7, v7, v23
	WORD $0x2E2128E7 // sqxtun.8b v7, v7
	WORD $0x0C837047 // st1.8b { v7 }, [x2], x3
	WORD $0x0E612863 // xtn.4h v3, v3
	WORD $0x4E612983 // xtn2.8h v3, v12
	WORD $0x4E778463 // add.8h v3, v3, v23
	WORD $0x2E212863 // sqxtun.8b v3, v3
	WORD $0x0C837043 // st1.8b { v3 }, [x2], x3
	WORD $0x0E612A73 // xtn.4h v19, v19
	WORD $0x4E612893 // xtn2.8h v19, v4
	WORD $0x4E778673 // add.8h v19, v19, v23
	WORD $0x2E212A73 // sqxtun.8b v19, v19
	WORD $0x0C837053 // st1.8b { v19 }, [x2], x3
	WORD $0x0E612908 // xtn.4h v8, v8
	WORD $0x4E6129C8 // xtn2.8h v8, v14
	WORD $0x4E778508 // add.8h v8, v8, v23
	WORD $0x2E212908 // sqxtun.8b v8, v8
	WORD $0x0C837048 // st1.8b { v8 }, [x2], x3
	RET

DATA ·constYcc+0(SB)/4, $91881
DATA ·constYcc+4(SB)/4, $22554
DATA ·constYcc+8(SB)/4, $46802
DATA ·constYcc+12(SB)/4, $116130
GLOBL ·constYcc(SB), RODATA|NOPTR, $16

// func yccN(dst, y, cb, cr *byte, n int)
// Pasa n grupos de 16 píxeles a RGB, como color.YCbCrToRGB.
TEXT ·yccN(SB), NOSPLIT, $0-40
	MOVD dst+0(FP), R0
	MOVD y+8(FP), R1
	MOVD cb+16(FP), R2
	MOVD cr+24(FP), R3
	MOVD n+32(FP), R5
	MOVD $·constYcc(SB), R4
	WORD $0x4C40789E // ld1.4s { v30 }, [x4]
	WORD $0x4F04E41F // movi.16b v31, #0x80
vuelta:
	WORD $0x4CDF7020 // ld1.16b { v0 }, [x1], #16
	WORD $0x4CDF7041 // ld1.16b { v1 }, [x2], #16
	WORD $0x4CDF7062 // ld1.16b { v2 }, [x3], #16
	WORD $0x2E3F2023 // usubl.8h v3, v1, v31
	WORD $0x6E3F2024 // usubl2.8h v4, v1, v31
	WORD $0x2E3F2045 // usubl.8h v5, v2, v31
	WORD $0x6E3F2046 // usubl2.8h v6, v2, v31
	WORD $0x4E003807 // zip1.16b v7, v0, v0
	WORD $0x4E007810 // zip2.16b v16, v0, v0
	WORD $0x2F08A411 // ushll.8h v17, v0, #0x0
	WORD $0x6F08A412 // ushll2.8h v18, v0, #0x0
	WORD $0x4E5138F4 // zip1.8h v20, v7, v17
	WORD $0x4E5178F5 // zip2.8h v21, v7, v17
	WORD $0x4E523A16 // zip1.8h v22, v16, v18
	WORD $0x4E527A17 // zip2.8h v23, v16, v18
	WORD $0x4EB41E98 // mov.16b v24, v20
	WORD $0x0F10A4B3 // sshll.4s v19, v5, #0x0
	WORD $0x6F9E0278 // mla.4s v24, v19, v30[0]
	WORD $0x4EB51EB9 // mov.16b v25, v21
	WORD $0x4F10A4B3 // sshll2.4s v19, v5, #0x0
	WORD $0x6F9E0279 // mla.4s v25, v19, v30[0]
	WORD $0x4EB61EDA // mov.16b v26, v22
	WORD $0x0F10A4D3 // sshll.4s v19, v6, #0x0
	WORD $0x6F9E027A // mla.4s v26, v19, v30[0]
	WORD $0x4EB71EFB // mov.16b v27, v23
	WORD $0x4F10A4D3 // sshll2.4s v19, v6, #0x0
	WORD $0x6F9E027B // mla.4s v27, v19, v30[0]
	WORD $0x0F108718 // shrn.4h v24, v24, #0x10
	WORD $0x4F108738 // shrn2.8h v24, v25, #0x10
	WORD $0x0F10875A // shrn.4h v26, v26, #0x10
	WORD $0x4F10877A // shrn2.8h v26, v27, #0x10
	WORD $0x2E212B08 // sqxtun.8b v8, v24
	WORD $0x6E212B48 // sqxtun2.16b v8, v26
	WORD $0x4EB41E98 // mov.16b v24, v20
	WORD $0x0F10A473 // sshll.4s v19, v3, #0x0
	WORD $0x6FBE4278 // mls.4s v24, v19, v30[1]
	WORD $0x0F10A4B3 // sshll.4s v19, v5, #0x0
	WORD $0x6F9E4A78 // mls.4s v24, v19, v30[2]
	WORD $0x4EB51EB9 // mov.16b v25, v21
	WORD $0x4F10A473 // sshll2.4s v19, v3, #0x0
	WORD $0x6FBE4279 // mls.4s v25, v19, v30[1]
	WORD $0x4F10A4B3 // sshll2.4s v19, v5, #0x0
	WORD $0x6F9E4A79 // mls.4s v25, v19, v30[2]
	WORD $0x4EB61EDA // mov.16b v26, v22
	WORD $0x0F10A493 // sshll.4s v19, v4, #0x0
	WORD $0x6FBE427A // mls.4s v26, v19, v30[1]
	WORD $0x0F10A4D3 // sshll.4s v19, v6, #0x0
	WORD $0x6F9E4A7A // mls.4s v26, v19, v30[2]
	WORD $0x4EB71EFB // mov.16b v27, v23
	WORD $0x4F10A493 // sshll2.4s v19, v4, #0x0
	WORD $0x6FBE427B // mls.4s v27, v19, v30[1]
	WORD $0x4F10A4D3 // sshll2.4s v19, v6, #0x0
	WORD $0x6F9E4A7B // mls.4s v27, v19, v30[2]
	WORD $0x0F108718 // shrn.4h v24, v24, #0x10
	WORD $0x4F108738 // shrn2.8h v24, v25, #0x10
	WORD $0x0F10875A // shrn.4h v26, v26, #0x10
	WORD $0x4F10877A // shrn2.8h v26, v27, #0x10
	WORD $0x2E212B09 // sqxtun.8b v9, v24
	WORD $0x6E212B49 // sqxtun2.16b v9, v26
	WORD $0x4EB41E98 // mov.16b v24, v20
	WORD $0x0F10A473 // sshll.4s v19, v3, #0x0
	WORD $0x6FBE0A78 // mla.4s v24, v19, v30[3]
	WORD $0x4EB51EB9 // mov.16b v25, v21
	WORD $0x4F10A473 // sshll2.4s v19, v3, #0x0
	WORD $0x6FBE0A79 // mla.4s v25, v19, v30[3]
	WORD $0x4EB61EDA // mov.16b v26, v22
	WORD $0x0F10A493 // sshll.4s v19, v4, #0x0
	WORD $0x6FBE0A7A // mla.4s v26, v19, v30[3]
	WORD $0x4EB71EFB // mov.16b v27, v23
	WORD $0x4F10A493 // sshll2.4s v19, v4, #0x0
	WORD $0x6FBE0A7B // mla.4s v27, v19, v30[3]
	WORD $0x0F108718 // shrn.4h v24, v24, #0x10
	WORD $0x4F108738 // shrn2.8h v24, v25, #0x10
	WORD $0x0F10875A // shrn.4h v26, v26, #0x10
	WORD $0x4F10877A // shrn2.8h v26, v27, #0x10
	WORD $0x2E212B0A // sqxtun.8b v10, v24
	WORD $0x6E212B4A // sqxtun2.16b v10, v26
	WORD $0x4C9F4008 // st3.16b { v8, v9, v10 }, [x0], #48
	SUBS $1, R5
	BNE vuelta
	RET

// func doblarN(dst, src *byte, n int)
// Repite cada octeto dos veces, en n grupos de 16.
TEXT ·doblarN(SB), NOSPLIT, $0-24
	MOVD dst+0(FP), R0
	MOVD src+8(FP), R1
	MOVD n+16(FP), R5
vuelta:
	WORD $0x4CDF7020 // ld1.16b { v0 }, [x1], #16
	WORD $0x4E007802 // zip2.16b v2, v0, v0
	WORD $0x4E003801 // zip1.16b v1, v0, v0
	WORD $0x4C9FA001 // st1.16b { v1, v2 }, [x0], #32
	SUBS $1, R5
	BNE vuelta
	RET

// func sumarPesoN(acc *uint32, b *byte, n int, p int)
// Suma en acc los octetos de b por p (16 bits), en n grupos de 16.
TEXT ·sumarPesoN(SB), NOSPLIT, $0-32
	MOVD acc+0(FP), R0
	MOVD b+8(FP), R1
	MOVD n+16(FP), R5
	MOVD p+24(FP), R4
	WORD $0x4E020C9F // dup.8h v31, w4
vuelta:
	WORD $0x4CDF7020 // ld1.16b { v0 }, [x1], #16
	WORD $0x4C402804 // ld1.4s { v4, v5, v6, v7 }, [x0]
	WORD $0x2F08A401 // ushll.8h v1, v0, #0x0
	WORD $0x6F08A402 // ushll2.8h v2, v0, #0x0
	WORD $0x2E7F8024 // umlal.4s v4, v1, v31
	WORD $0x6E7F8025 // umlal2.4s v5, v1, v31
	WORD $0x2E7F8046 // umlal.4s v6, v2, v31
	WORD $0x6E7F8047 // umlal2.4s v7, v2, v31
	WORD $0x4C9F2804 // st1.4s { v4, v5, v6, v7 }, [x0], #64
	SUBS $1, R5
	BNE vuelta
	RET
