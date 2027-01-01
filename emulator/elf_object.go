// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package emulator

import (
	"debug/elf"
	"fmt"
	"os"
	"slices"
)

// Writing relocatable ELF objects (ET_REL) for a linker, and loading the
// executable that it makes.  An object has a .text section and a .data
// section, any number of other sections, such as debug info, a symbol
// table, and the relocations for each section.

// An object's contents.  Symbol and relocation offsets are in bytes from
// the start of their sections.
type ObjectT struct {
	Text        []byte
	Data        []byte
	Symbols     []*ObjectSymbolT
	TextRelocs  []*RelocT
	DataRelocs  []*RelocT
	DataAligned int // the alignment of the .data section, in bytes
	// Other sections, such as debug info and .init_array.
	Sections []*ObjectSectionT
}

// Another section and its relocations.  Type, Flags, and Align default
// to a section of data that is not loaded, such as debug info, with no
// alignment.
type ObjectSectionT struct {
	Name   string
	Type   elf.SectionType // SHT_PROGBITS if zero
	Flags  elf.SectionFlag
	Align  int // in bytes
	Data   []byte
	Relocs []*RelocT
}

// Adds 'symbol' to the object's symbols.
func (object *ObjectT) AddSymbol(symbol *ObjectSymbolT) {
	object.Symbols = append(object.Symbols, symbol)
}

// Adds 'reloc' to the relocations of .text.
func (object *ObjectT) AddTextReloc(reloc *RelocT) {
	object.TextRelocs = append(object.TextRelocs, reloc)
}

// Adds 'reloc' to the relocations of .data.
func (object *ObjectT) AddDataReloc(reloc *RelocT) {
	object.DataRelocs = append(object.DataRelocs, reloc)
}

// Adds 'section' to the object's other sections.
func (object *ObjectT) AddSection(section *ObjectSectionT) {
	object.Sections = append(object.Sections, section)
}

// The sections that a symbol can be in.
const (
	UndefinedSection = iota
	TextSection
	DataSection
)

type ObjectSymbolT struct {
	Name    string
	Section int
	Value   uint64 // offset in its section
	Size    uint64
	Global  bool
	Type    elf.SymType // STT_FUNC, STT_OBJECT, or STT_NOTYPE
}

// A relocation of the bytes at Offset, which refers to Symbol plus
// Addend.  A section's name, such as ".text" or ".debug_line", is its
// section symbol.
type RelocT struct {
	Offset uint64
	Type   elf.R_RISCV
	Symbol string
	Addend int64
}

// Writes 'object' to 'filename' as a relocatable ELF file.
func WriteElfObject(object *ObjectT, filename string) error {
	const (
		ehdrSize = 64
		shdrSize = 64
		symSize  = 24
		relaSize = 24
	)
	type sectionT struct {
		name      string
		shType    elf.SectionType
		flags     elf.SectionFlag
		data      []byte
		link      int
		info      int
		addralign int
		entsize   int
		relocs    []*RelocT
	}
	// The sections with contents come first, after the null section,
	// each with a section symbol, then the symbol table and its strings,
	// the relocations, and the section names.
	sections := []*sectionT{
		{},
		{name: ".text", shType: elf.SHT_PROGBITS,
			flags: elf.SHF_ALLOC | elf.SHF_EXECINSTR,
			data:  object.Text, addralign: 4, relocs: object.TextRelocs},
		{name: ".data", shType: elf.SHT_PROGBITS,
			flags: elf.SHF_ALLOC | elf.SHF_WRITE,
			data:  object.Data, addralign: max(8, object.DataAligned),
			relocs: object.DataRelocs},
	}
	for _, section := range object.Sections {
		shType := section.Type
		if shType == 0 {
			shType = elf.SHT_PROGBITS
		}
		sections = append(sections, &sectionT{name: section.Name, shType: shType,
			flags: section.Flags, data: section.Data,
			addralign: max(1, section.Align),
			relocs:    section.Relocs})
	}
	contentCount := len(sections) // the null section and those with contents
	symtabIndex := len(sections)
	strtabIndex := symtabIndex + 1

	// The symbol table: the null symbol, the section symbols, the local
	// symbols, and then the global ones, as ELF requires.
	strtab := []byte{0}
	addString := func(table *[]byte, name string) uint32 {
		offset := uint32(len(*table))
		*table = append(*table, name...)
		*table = append(*table, 0)
		return offset
	}
	symtab := make([]byte, symSize) // the null symbol
	symbolIndexes := map[string]int{}
	count := 1
	addSymbol := func(
		name uint32,
		info elf.SymType,
		bind elf.SymBind,
		shndx int,
		value, size uint64,
	) {
		symtab = slices.Concat(symtab,
			uint32Bytes(name),
			[]byte{byte(bind)<<4 | byte(info), 0},
			uint16Bytes(uint16(shndx)),
			uint64Bytes(value),
			uint64Bytes(size))
		count += 1
	}
	for i := 1; i < contentCount; i++ {
		symbolIndexes[sections[i].name] = count
		addSymbol(0, elf.STT_SECTION, elf.STB_LOCAL, i, 0, 0)
	}
	sectionIndexes := []int{0, 1, 2} // undefined, .text, .data
	firstGlobal := 0
	for _, global := range []bool{false, true} {
		if global {
			firstGlobal = count
		}
		for _, symbol := range object.Symbols {
			if symbol.Global != global {
				continue
			}
			bind := elf.STB_LOCAL
			if global {
				bind = elf.STB_GLOBAL
			}
			_, found := symbolIndexes[symbol.Name]
			if found && global {
				return fmt.Errorf("WriteElfObject: symbol %s is defined twice",
					symbol.Name)
			}
			symbolIndexes[symbol.Name] = count
			addSymbol(addString(&strtab, symbol.Name), symbol.Type, bind,
				sectionIndexes[symbol.Section], symbol.Value, symbol.Size)
		}
	}
	sections = append(sections,
		&sectionT{name: ".symtab", shType: elf.SHT_SYMTAB, data: symtab,
			link: strtabIndex, info: firstGlobal, addralign: 8, entsize: symSize},
		&sectionT{name: ".strtab", shType: elf.SHT_STRTAB, data: strtab,
			addralign: 1})

	for i := 1; i < contentCount; i++ {
		section := sections[i]
		if len(section.relocs) == 0 {
			continue
		}
		rela := []byte{}
		for _, reloc := range section.relocs {
			index, found := symbolIndexes[reloc.Symbol]
			if !found {
				return fmt.Errorf("WriteElfObject: relocation of unknown symbol %s",
					reloc.Symbol)
			}
			rela = slices.Concat(rela,
				uint64Bytes(reloc.Offset),
				uint64Bytes(uint64(index)<<32|uint64(reloc.Type)),
				uint64Bytes(uint64(reloc.Addend)))
		}
		sections = append(sections,
			&sectionT{name: ".rela" + section.name, shType: elf.SHT_RELA,
				flags: elf.SHF_INFO_LINK, data: rela, link: symtabIndex, info: i,
				addralign: 8, entsize: relaSize})
	}
	shstrtab := []byte{0}
	nameOffsets := make([]uint32, len(sections)+1)
	for i, section := range sections[1:] {
		nameOffsets[i+1] = addString(&shstrtab, section.name)
	}
	shstrtabIndex := len(sections)
	nameOffsets[shstrtabIndex] = addString(&shstrtab, ".shstrtab")
	sections = append(sections, &sectionT{name: ".shstrtab", shType: elf.SHT_STRTAB,
		data: shstrtab, addralign: 1})

	// The section data follows the ELF header, each aligned, and then
	// the section headers.
	blocks := [][]byte{}
	offset := ehdrSize
	offsets := make([]int, len(sections))
	for i, section := range sections[1:] {
		align := max(1, section.addralign)
		padding := (align - offset%align) % align
		blocks = append(blocks, make([]byte, padding))
		offset += padding
		offsets[i+1] = offset
		blocks = append(blocks, section.data)
		offset += len(section.data)
	}
	padding := (8 - offset%8) % 8
	blocks = append(blocks, make([]byte, padding))
	shoff := offset + padding
	headers := make([]byte, shdrSize) // the null section's
	for i, section := range sections[1:] {
		headers = slices.Concat(headers,
			uint32Bytes(nameOffsets[i+1]),
			uint32Bytes(uint32(section.shType)),
			uint64Bytes(uint64(section.flags)),
			uint64Bytes(0), // address
			uint64Bytes(uint64(offsets[i+1])),
			uint64Bytes(uint64(len(section.data))),
			uint32Bytes(uint32(section.link)),
			uint32Bytes(uint32(section.info)),
			uint64Bytes(uint64(section.addralign)),
			uint64Bytes(uint64(section.entsize)))
	}

	header := slices.Concat(
		[]byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		uint16Bytes(uint16(elf.ET_REL)),
		uint16Bytes(uint16(elf.EM_RISCV)),
		uint32Bytes(1), // version
		uint64Bytes(0), // entry point
		uint64Bytes(0), // program header offset
		uint64Bytes(uint64(shoff)),
		uint32Bytes(0), // flags: soft float ABI, no compressed instructions
		uint16Bytes(ehdrSize),
		uint16Bytes(0), // program header size
		uint16Bytes(0), // number of program headers
		uint16Bytes(shdrSize),
		uint16Bytes(uint16(len(sections))),
		uint16Bytes(uint16(shstrtabIndex)))
	bytes := slices.Concat(header, slices.Concat(blocks...), headers)
	return os.WriteFile(filename, bytes, 0644)
}

// Makes a CPU with the loadable segments of the executable ELF file
// 'filename' in its memory, and its pc at the file's entry point.  The
// file's ProfileMapSection, if it has one, is kept for WriteProfile.
func LoadElf(filename string) (*CpuT, error) {
	file, err := elf.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	cpu := NewCpu()
	cpu.Pc = file.Entry
	for _, prog := range file.Progs {
		if prog.Type != elf.PT_LOAD || prog.Memsz == 0 {
			continue
		}
		if prog.Vaddr < MemoryStart || ProgramLimit < prog.Vaddr+prog.Memsz {
			return nil, fmt.Errorf(
				"a segment of %s, at %X-%X, is outside the program's space, %X-%X",
				filename, prog.Vaddr, prog.Vaddr+prog.Memsz, uint64(MemoryStart),
				uint64(ProgramLimit))
		}
		data := make([]byte, prog.Memsz)
		// A segment with nothing in the file, such as .bss, is all
		// zeros.  Reading nothing from it would give io.EOF.
		if 0 < prog.Filesz {
			_, err := prog.ReadAt(data[:prog.Filesz], 0)
			if err != nil {
				return nil, fmt.Errorf("reading a segment of %s: %w", filename, err)
			}
		}
		cpu.CopyToMemory(prog.Vaddr, data)
		cpu.Segments = append(cpu.Segments,
			SegmentT{Address: prog.Vaddr, Size: prog.Memsz})
	}
	section := file.Section(ProfileMapSection)
	if section != nil {
		cpu.profileMap, err = section.Data()
		if err != nil {
			return nil, fmt.Errorf("reading the %s section of %s: %w",
				ProfileMapSection, filename, err)
		}
	}
	return cpu, nil
}
