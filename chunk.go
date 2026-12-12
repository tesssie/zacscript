package main

import (
	"fmt"
	"sort"
)

const OpReturn byte = 0
const OpConstant byte = 1
const OpConstantLong byte = 2
const OpNegate byte = 3
const OpAdd byte = 4
const OpSubtract byte = 5
const OpMultiply byte = 6
const OpDivide byte = 7
const OpNil byte = 8
const OpTrue byte = 9
const OpFalse byte = 10
const OpNot byte = 11
const OpEqual byte = 12
const OpLess byte = 13
const OpGreater byte = 14
const OpLessEqual byte = 15
const OpGreaterEqual byte = 16
const OpNotEqual byte = 17
const OpPrint byte = 18
const OpPop byte = 19
const OpHalt byte = 20
const OpGetGlobal byte = 21
const OpSetGlobal byte = 22
const OpDefineGlobal byte = 23
const OpGetLocal byte = 24
const OpSetLocal byte = 25
const OpGetLocalLong byte = 26
const OpSetLocalLong byte = 27
const OpJump byte = 28
const OpJumpIfFalse byte = 29
const OpDup byte = 30
const OpLoop byte = 31
const OpTry byte = 32
const OpEndTry byte = 33
const OpClass byte = 34
const OpClassLong byte = 35
const OpCall byte = 36
const OpGetProperty byte = 37
const OpGetPropertyLong byte = 38
const OpSetProperty byte = 39
const OpSetPropertyLong byte = 40
const OpGetIndex byte = 41
const OpSetIndex byte = 42
const OpMethod byte = 43
const OpMethodLong byte = 44
const OpInvoke byte = 45
const OpInvokeLong byte = 46
const OpInvokeIndex byte = 47
const OpDelegate byte = 48
const OpDelegateLong byte = 49
const OpEndClass byte = 50
const OpAssert byte = 51
const OpCheckType byte = 52
const OpList byte = 53     // count (1 byte), item type (3-byte index into typeChecks)
const OpForEach byte = 54  // list slot (3 bytes), exit jump (2 bytes)
const OpContract byte = 55 // diagnostic constant for a clause or old capture
const OpEndCapture byte = 56
const OpCheckContract byte = 57
const OpCheckReturn byte = 58
const OpFinishReturn byte = 59
const OpException byte = 60
const OpRaise byte = 61
const OpRetry byte = 62
const OpEnterUse byte = 63
const OpRegisterUse byte = 64
const OpExitUse byte = 65
const OpCommitRetry byte = 66

const maxLongOperand = 0xFFFFFF

type LineEntry struct {
	Offset int
	Line   int
	span   byteRange
}

type Chunk struct {
	Code       []byte
	Lines      []LineEntry
	source     *sourceFile
	span       sourceSpan // Only operations that can fail or call need precise spans.
	Constants  ValueArray
	globals    *globalTable
	delegates  []delegateSpec
	typeChecks []typedName      // Operands of OP_CHECK_TYPE.
	rescues    [][]rescueClause // Ordered filters and absolute targets for each OP_TRY.
}

func (c *Chunk) readOperand(offset, width int) (int, bool) {
	if len(c.Code)-offset < width {
		return 0, false
	}
	value := 0
	for _, b := range c.Code[offset : offset+width] {
		value = value<<8 | int(b)
	}
	return value, true
}

func (c *Chunk) Write(b byte, line int) {
	last := len(c.Lines) - 1
	span := byteRange{uint32(c.span.start), uint32(c.span.end)}
	if last < 0 || c.Lines[last].Line != line || c.Lines[last].span != span {
		c.Lines = append(c.Lines, LineEntry{Offset: len(c.Code), Line: line, span: span})
	}
	c.Code = append(c.Code, b)
}

// GetLine returns (0, false) when offset is outside the bytecode.
func (c *Chunk) GetLine(offset int) (int, bool) {
	entry, ok := c.lineEntry(offset)
	return entry.Line, ok
}

func (c *Chunk) lineEntry(offset int) (LineEntry, bool) {
	if offset < 0 || offset >= len(c.Code) {
		return LineEntry{}, false
	}
	// Find the first range starting after offset, then take its predecessor.
	index := sort.Search(len(c.Lines), func(i int) bool {
		return c.Lines[i].Offset > offset
	}) - 1
	if index < 0 {
		return LineEntry{}, false
	}
	return c.Lines[index], true
}

// truncate drops the code from offset on. The constant pool keeps its
// entries, so values added while that code was compiled stay reachable.
func (c *Chunk) truncate(offset int) {
	c.span = sourceSpan{}
	c.Code = c.Code[:offset]
	for len(c.Lines) > 0 && c.Lines[len(c.Lines)-1].Offset >= offset {
		c.Lines = c.Lines[:len(c.Lines)-1]
	}
}

func (c *Chunk) AddConstant(value Value) int {
	c.Constants.Write(value)
	return len(c.Constants.Values) - 1
}

// WriteConstant appends value and emits a short or big-endian 24-bit constant
// instruction. If the next index exceeds 0xFFFFFF, it returns an error without
// changing the chunk. Every emitted byte receives the supplied source line.
func (c *Chunk) WriteConstant(value Value, line int) error {
	index, err := c.addBytecodeConstant(value)
	if err != nil {
		return err
	}
	if index <= 0xFF {
		c.Write(OpConstant, line)
		c.Write(byte(index), line)
	} else {
		c.writeLongInstruction(OpConstantLong, index, line)
	}
	return nil
}

func (c *Chunk) addBytecodeConstant(value Value) (int, error) {
	index := len(c.Constants.Values)
	if index > maxLongOperand {
		return 0, fmt.Errorf("constant index %d exceeds 24-bit limit 0xFFFFFF", index)
	}
	return c.AddConstant(value), nil
}

func (c *Chunk) writeLongInstruction(opcode byte, index, line int) {
	c.Write(opcode, line)
	c.writeOperand(index, 3, line)
}

// writeOperand appends value as a big-endian operand of width bytes.
func (c *Chunk) writeOperand(value, width, line int) {
	for shift := 8 * (width - 1); shift >= 0; shift -= 8 {
		c.Write(byte(value>>shift), line)
	}
}
