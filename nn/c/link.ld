/* Copyright 2026 Richard Kelsey. All rights reserved.
   See file LICENSE for notices and license. */

/* Everything goes in the emulator's program space, which starts at
   0x80000000 and is 1 MB long. */

ENTRY(_start)
SECTIONS {
  . = 0x80000000;
  .text : { *(.text.start) *(.text .text.*) }
  .rodata : { *(.rodata .rodata.* .srodata .srodata.*) }
  .data : { *(.data .data.* .sdata .sdata.*) }
  .bss : { *(.bss .bss.* .sbss .sbss.* COMMON) }
}
