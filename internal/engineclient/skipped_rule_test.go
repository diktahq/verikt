package engineclient

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	pb "github.com/diktahq/verikt/internal/engineclient/pb"
	"github.com/diktahq/verikt/internal/project"
)

// The engine that comes with verikt answers for every rule, so only an engine that
// leaves one out shows that Check compares the answers with the rules.
func TestCheckFailsWhenTheEngineLeavesOutARule(t *testing.T) {
	answer, err := proto.Marshal(&pb.EngineResponse{
		Payload: &pb.EngineResponse_CheckComplete{CheckComplete: &pb.CheckComplete{}},
	})
	require.NoError(t, err)
	var message bytes.Buffer
	require.NoError(t, binary.Write(&message, binary.LittleEndian, uint32(len(answer))))
	message.Write(answer)
	engine := filepath.Join(t.TempDir(), "engine")
	require.NoError(t, os.WriteFile(engine+".answer", message.Bytes(), 0o600))
	require.NoError(t, os.WriteFile(engine, []byte("#!/bin/sh\ncat > /dev/null\ncat \"$0.answer\"\n"), 0o700)) //nolint:gosec // G306: a script has to be executable

	_, err = New(engine).Check(context.Background(), project.Project{Root: t.TempDir()}, []*pb.Rule{{Id: "no-println"}})

	require.ErrorContains(t, err, `the engine did not run rule "no-println"`)
}
