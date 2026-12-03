# Expand local variable capacity

**Status** Implemented

## Context

Zacscript numbers active locals by their position in the compiler's locals slice. The VM uses that number to index its value stack. Previously, a local instruction encoded a slot in one byte, and the VM stack had 256 entries shared by locals and expression temporaries. A block could fill all 256 entries and then run out of stack space when an expression tried to push a result.

## Decision

Use the existing one-byte operands for slots 0–255. Add `OP_GET_LOCAL_LONG` and `OP_SET_LOCAL_LONG` for larger slots. Encode their operands as three big-endian bytes, following the existing long constant format. The compiler chooses the instruction width from the slot number, and the VM and disassembler decode the matching width. Local assignment continues to leave the assigned value on top of the stack.

Replace the VM's fixed array with a growable Go slice. A local's index stays valid when the backing array grows. Popping locals at block exit makes their slots available to later blocks.

Check the compiler's local count against the operand format. A 24-bit operand can encode slots 0 through 16,777,215. The VM grows as values are pushed, subject to available memory. The compiler can keep resolving names with its existing backward scan.

## Alternatives

- **A JVM-style `wide` prefix.** One prefix can widen several instruction families. With a two-byte index, a prefixed access takes four bytes: one prefix, one opcode, and two operand bytes. The proposed long form also takes four bytes and carries a three-byte index. The dedicated opcode tells the decoder the operand width immediately. That fits Zacscript's existing decoder and disassembler with two local instructions to extend.
- **Use wide operands for every local access.** This gives each operation one encoding and adds two bytes to every access, including reads and writes to the first 256 slots.
- **Increase the fixed stack size.** A larger array is simple and gives each VM a predictable capacity. It allocates that capacity up front and still sets a fixed ceiling on the combined number of locals and temporaries.

## Consequences

Existing short instructions retain their byte encoding. Either encoding gives script authors the same larger local capacity up to their respective index limits, with the same syntax and assignment behavior. The performance difference between the encodings is unmeasured. Growing the stack can allocate and copy values. With the higher local limit, the compiler's backward scan may cost more for large blocks with frequent references to older locals.

Verify the boundary with 257 simultaneously active locals. Read and assign slots 255 and 256, use the assigned value in an expression, and check that the stack has room for temporaries. Check both disassembly widths and confirm a later block can reuse slots.
