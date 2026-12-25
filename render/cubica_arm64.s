#include "textflag.h"

// func cubicaN(px *float32, paso int, cu, cv, s *[4]float32)
// Los 4 x 4 píxeles desde px (paso octetos por fila) por los pesos cu y cv, sin bajar de cero.
TEXT ·cubicaN(SB), NOSPLIT, $0-40
	MOVD px+0(FP), R0
	MOVD paso+8(FP), R1
	MOVD cu+16(FP), R2
	MOVD cv+24(FP), R3
	MOVD s+32(FP), R4
	WORD $0x4C407850 // ld1.4s { v16 }, [x2]
	WORD $0x4C407871 // ld1.4s { v17 }, [x3]
	WORD $0x4CC12800 // ld1.4s { v0, v1, v2, v3 }, [x0], x1
	WORD $0x4F909004 // fmul.4s v4, v0, v16[0]
	WORD $0x4FB01024 // fmla.4s v4, v1, v16[1]
	WORD $0x4F901844 // fmla.4s v4, v2, v16[2]
	WORD $0x4FB01864 // fmla.4s v4, v3, v16[3]
	WORD $0x4CC12800 // ld1.4s { v0, v1, v2, v3 }, [x0], x1
	WORD $0x4F909005 // fmul.4s v5, v0, v16[0]
	WORD $0x4FB01025 // fmla.4s v5, v1, v16[1]
	WORD $0x4F901845 // fmla.4s v5, v2, v16[2]
	WORD $0x4FB01865 // fmla.4s v5, v3, v16[3]
	WORD $0x4CC12800 // ld1.4s { v0, v1, v2, v3 }, [x0], x1
	WORD $0x4F909006 // fmul.4s v6, v0, v16[0]
	WORD $0x4FB01026 // fmla.4s v6, v1, v16[1]
	WORD $0x4F901846 // fmla.4s v6, v2, v16[2]
	WORD $0x4FB01866 // fmla.4s v6, v3, v16[3]
	WORD $0x4CC12800 // ld1.4s { v0, v1, v2, v3 }, [x0], x1
	WORD $0x4F909007 // fmul.4s v7, v0, v16[0]
	WORD $0x4FB01027 // fmla.4s v7, v1, v16[1]
	WORD $0x4F901847 // fmla.4s v7, v2, v16[2]
	WORD $0x4FB01867 // fmla.4s v7, v3, v16[3]
	WORD $0x4F919094 // fmul.4s v20, v4, v17[0]
	WORD $0x4FB110B4 // fmla.4s v20, v5, v17[1]
	WORD $0x4F9118D4 // fmla.4s v20, v6, v17[2]
	WORD $0x4FB118F4 // fmla.4s v20, v7, v17[3]
	WORD $0x4F000415 // movi.4s v21, #0x0
	WORD $0x4E35F694 // fmax.4s v20, v20, v21
	WORD $0x4C007894 // st1.4s { v20 }, [x4]
	RET
