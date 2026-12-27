package mcp

import (
	"bufio"
	"context"
	"errors"
	"io"
	"sync"
)

// maxMessageBytes bounds one JSON-RPC line. A tool call carries a query and a few
// options; 8 MiB is three orders of magnitude more than the protocol needs, and
// without a cap a client can grow the process one line at a time.
const maxMessageBytes = 8 << 20

// ServeStdio runs the stdio transport: one JSON-RPC message per line in, one
// response line out. It returns when the reader ends (the client closed stdin),
// which is how an MCP client shuts a server down.
//
// Writes are serialised: the protocol allows concurrency, and two tool calls
// answering at once must not interleave half-lines on stdout.
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	reader := bufio.NewReaderSize(in, 64<<10)
	writer := bufio.NewWriter(out)
	var writeMu sync.Mutex

	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		line, err := readLine(reader)
		if len(line) > 0 {
			response := s.HandleMessage(ctx, line)
			if response != nil {
				writeMu.Lock()
				if _, werr := writer.Write(append(response, '\n')); werr != nil {
					writeMu.Unlock()
					return werr
				}
				if werr := writer.Flush(); werr != nil {
					writeMu.Unlock()
					return werr
				}
				writeMu.Unlock()
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			if errors.Is(err, errLineTooLong) {
				// A single oversized message is the client's bug; answer it with a
				// protocol error and keep serving instead of killing the session.
				response := marshalResponse(rpcResponse{
					JSONRPC: "2.0",
					Error:   &rpcError{Code: CodeInvalidRequest, Message: "message larger than 8 MiB"},
				})
				writeMu.Lock()
				_, _ = writer.Write(append(response, '\n'))
				_ = writer.Flush()
				writeMu.Unlock()
				continue
			}
			return err
		}
	}
}

// errLineTooLong is returned by readLine when a message exceeds maxMessageBytes.
var errLineTooLong = errors.New("mcp: message too long")

// readLine reads one newline-terminated message, bounded by maxMessageBytes. The
// returned slice excludes the newline so the JSON decoder sees clean input.
func readLine(reader *bufio.Reader) ([]byte, error) {
	line := make([]byte, 0, 512)
	for {
		chunk, err := reader.ReadSlice('\n')
		if len(line)+len(chunk) > maxMessageBytes {
			// Discard the remainder of the oversized line so the next read starts at
			// a message boundary.
			for err == bufio.ErrBufferFull {
				_, err = reader.ReadSlice('\n')
			}
			return nil, errLineTooLong
		}
		line = append(line, chunk...)
		if err == nil {
			break
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		// EOF or a real read error: hand back what arrived so a final unterminated
		// message is still answered.
		return trimNewline(line), err
	}
	return trimNewline(line), nil
}

func trimNewline(line []byte) []byte {
	for len(line) > 0 && (line[len(line)-1] == '\n' || line[len(line)-1] == '\r') {
		line = line[:len(line)-1]
	}
	return line
}
