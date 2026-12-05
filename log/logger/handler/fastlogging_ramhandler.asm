        CPU     80C167
        INCLUDE "reg166.inc"

newdist         EQU     07A00h
resptype        EQU     07AC0h
orgdistadr      EQU     07AC2h
orgdistseg      EQU     07AC4h
recbufptr       EQU     07AC6h
reclen          EQU     07AC8h
setupcomplete   EQU     07ACAh

        ORG     0

        EXTS    #038h,#1
        MOV     R15,setupcomplete
        JMPR    Z,validhandler

handlersetup:
        EXTS    #038h,#2
        MOV     R14,orgdistadr
        MOV     R15,orgdistseg
        MOV     R13,#newdist
        ADD     R14,#4
        ADD     R13,#4

tablecopyloop:
        EXTP    R15,#2
        MOV     R4,[R14+]
        MOV     R5,[R14+]
        CMPB    RH5,#0
        JMPR    NZ,finishedcopy
        EXTS    #038h,#3
        MOV     [R13],R4
        ADD     R13,#2
        MOV     [R13],R5
        ADD     R13,#2
        JMPR    UC,tablecopyloop

finishedcopy:
        EXTS    #038h,#1
        MOV     setupcomplete,ZEROS

validhandler:
        EXTS    #038h,#1
        MOV     R13,recbufptr
        MOV     R13,[R13]
        MOVB    RL4,[R13]
        CMPB    RL4,#0BEh
        JMPR    Z,handlercode

originalroutine:
        EXTS    #038h,#2
        MOV     R4,orgdistseg
        MOV     R5,orgdistadr
        EXTP    R4,#2
        MOV     R4,[R5+]
        MOV     R5,[R5]
        PUSH    R5
        PUSH    R4
        RETS

handlercode:
        EXTS    #038h,#1
        MOV     R5,reclen
        MOVB    RL5,[R5]
        CMPB    RL5,#03h
        JMPR    Z,readmem

wrongargs:
        EXTS    #038h,#1
        MOV     R4,resptype
        MOV     R5,[R4]
        AND     R5,#0F7FFh
        MOV     [R4],R5
        MOVB    RL5,#07Fh
        MOVB    [R12],RL5
        MOVB    RL5,#0BEh
        MOVB    [R12+1],RL5
        MOVB    RL5,#013h
        MOVB    [R12+2],RL5
        MOV     R4,#3
        RETS

readmem:
        MOVB    RH5,[R13+1]
        MOVB    RL5,[R13+2]
        MOV     R15,R5
        MOV     R13,R12
        ADD     R13,#1

fastarrayloop:
        EXTS    #038h,#1
        MOVB    RH4,[R15+]
        JMPR    Z,fastcopyfinished
        EXTS    #038h,#3
        MOVB    RL4,[R15+]
        MOVB    RH5,[R15+]
        MOVB    RL5,[R15+]
        MOVBZ   R14,RL4

fastentryloop:
        EXTS    R14,#1
        MOVB    RL4,[R5+]
        MOVB    [R13],RL4
        ADD     R13,#1
        SUBB    RH4,#1
        JMPR    NZ,fastentryloop
        JMPR    UC,fastarrayloop

fastcopyfinished:
        MOVB    RL5,#0FEh
        MOVB    [R12],RL5
        EXTS    #038h,#1
        MOV     R4,resptype
        MOV     R5,[R4]
        OR      R5,#0800h
        MOV     [R4],R5
        SUB     R13,R12
        MOV     R4,R13
        RETS
        END
