package waggle

import (
	"bytes"
	"runtime"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"
	"github.com/sukunrt/go-waggle/pb"
)

func TestReceiveBuffer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tn := newTestNet(t, 2)
		n1, n2 := tn.Nodes[0], tn.Nodes[1]
		tp1, err := n1.Waggle.NewTopic("topic1", 0, nil)
		require.NoError(t, err)
		require.NoError(t, tp1.Subscribe())
		defer tp1.Close()
		tp2, err := n2.Waggle.NewTopic("topic1", 0, nil)
		require.NoError(t, err)
		defer tp2.Close()

		c1, err := n1.DialPeer(t.Context(), n2.P)
		require.NoError(t, err)
		defer c1.CloseWithError(0, "")
		c2, err := n2.Accept(t.Context())
		require.NoError(t, err)
		defer c2.CloseWithError(0, "")
		synctest.Wait()
		small := &pb.ObjectPieces{ObjectID: []byte("1"), Pieces: bytes.Repeat([]byte{1}, 100)}
		large := &pb.ObjectPieces{ObjectID: []byte("2"), Pieces: bytes.Repeat([]byte{2}, 100_000)}

		var start runtime.MemStats
		runtime.ReadMemStats(&start)
		allocated := func() uint64 {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			return m.TotalAlloc - start.TotalAlloc
		}

		n1.Waggle.AddPeer(n2.P, c1)
		s, err := c2.AcceptStream(t.Context())
		require.NoError(t, err)
		topicID, err := n2.Waggle.HandleInboundStream(n1.P, s)
		require.NoError(t, err)
		require.Equal(t, "topic1", topicID)
		// Let the reader reach its first read before measuring.
		synctest.Wait()
		require.Less(t, allocated(), uint64(maxMessageLength/2), "allocated before any message")

		require.Contains(t, tp2.PeersWithCapacity(), n1.P)
		for i, m := range []*pb.ObjectPieces{small, large, small} {
			tp2.SendMessage(n1.P, m)
			p, msg := tp1.ReceiveMessage()
			require.Equal(t, n2.P, p)
			require.Equal(t, m.ObjectID, msg.ObjectID)
			require.Equal(t, m.Pieces, msg.Pieces)
			if i == 0 {
				require.Less(t, allocated(), uint64(maxMessageLength/2), "allocated after a small message")
			}
		}
	})
}
