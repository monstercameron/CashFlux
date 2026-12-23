// SPDX-License-Identifier: MIT

package main

import (
	"io"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc"
)

const blobStreamChunkBytes = 64 << 10

// A server can end a call before it has everything, for example because the storage is full or the
// sign-in has run out. Sending fails with io.EOF then, which says nothing. The reason comes with the next
// answer.

// sendBlob sends a file in pieces and returns what the server says to it.
func sendBlob(stream grpc.ClientStream, header backendrpc.UploadBlobHeader, data []byte) (backendrpc.UploadBlobResponse, error) {
	var response backendrpc.UploadBlobResponse
	err := stream.SendMsg(&backendrpc.UploadBlobChunk{Header: &header})
	for err == nil && len(data) > 0 {
		n := min(len(data), blobStreamChunkBytes)
		err = stream.SendMsg(&backendrpc.UploadBlobChunk{Data: data[:n]})
		data = data[n:]
	}
	if err == nil {
		err = stream.CloseSend()
	}
	if err == nil || err == io.EOF {
		err = stream.RecvMsg(&response)
	}
	return response, err
}

// ask sends the one question of a call that is answered with a stream.
func ask(stream grpc.ClientStream, question any) error {
	if err := stream.SendMsg(question); err != nil && err != io.EOF {
		return err
	}
	return stream.CloseSend()
}
