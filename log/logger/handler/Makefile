# Rebuild ../handler.bin with Alfred Arnold AS (asl). Optional: not used by
# the top-level Makefile. Needs asl, p2bin, and reg166.inc on ASL_INCLUDE.

ASL ?= asl
P2BIN ?= p2bin
ASL_INCLUDE ?= /usr/local/include/asl
ASLFLAGS = -cpu 80C167 -i $(ASL_INCLUDE)

SRC = fastlogging_ramhandler.asm
REF = ../handler.bin
OUT = handler.bin
PFILE = handler.p

.PHONY: all check clean

all: check

# Assemble and require a byte match with the embedded blob.
check: $(OUT)
	cmp $(OUT) $(REF)

$(OUT): $(SRC)
	$(ASL) $(ASLFLAGS) $(SRC) -o $(PFILE)
	$(P2BIN) $(PFILE) $(OUT)

clean:
	rm -f $(OUT) $(PFILE) *.lst *.LOG
