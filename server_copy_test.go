package pufferpanel

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestServerCopyFrom(t *testing.T) {
	server := Server{}
	server.CopyFrom(&Server{Query: MetadataType{Type: "minecraft"}})
	require.Equal(t, "minecraft", server.Query.Type)
}
