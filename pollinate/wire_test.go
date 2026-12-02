package pollinate

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"
)

func testObjectID(committee uint64) ObjectID {
	id := ObjectID{CommitteeIndex: committee}
	id.Data.Slot = 1000
	id.Data.Index = 0
	for i := range 32 {
		id.Data.BeaconBlockRoot[i] = byte(i + 1)
		id.Data.Source.Root[i] = byte(0x40 + i)
		id.Data.Target.Root[i] = byte(0x80 + i)
	}
	id.Data.Source.Epoch = 30
	id.Data.Target.Epoch = 31
	return id
}

func TestObjectIDCodec(t *testing.T) {
	id := testObjectID(7)
	b := id.marshal()
	require.Len(t, b, 136)
	require.Equal(t, uint64(7), binary.LittleEndian.Uint64(b[0:]))
	require.Equal(t, uint64(1000), binary.LittleEndian.Uint64(b[8:]))
	require.Equal(t, uint64(0), binary.LittleEndian.Uint64(b[16:]))
	require.Equal(t, id.Data.BeaconBlockRoot[:], b[24:56])
	require.Equal(t, uint64(30), binary.LittleEndian.Uint64(b[56:]))
	require.Equal(t, id.Data.Source.Root[:], b[64:96])
	require.Equal(t, uint64(31), binary.LittleEndian.Uint64(b[96:]))
	require.Equal(t, id.Data.Target.Root[:], b[104:136])

	got, err := unmarshalObjectID(b)
	require.NoError(t, err)
	require.Equal(t, id, got)

	for _, n := range []int{0, 4, 135, 137} {
		_, err := unmarshalObjectID(make([]byte, n))
		require.Error(t, err, "len %d", n)
	}
}

func TestBitlistCodec(t *testing.T) {
	require.Equal(t, []byte{0x01}, newBitlist(0).appendSSZ(nil))

	b := newBitlist(5)
	b.set(0)
	b.set(4)
	require.Equal(t, []byte{0x31}, b.appendSSZ(nil))

	b = newBitlist(8)
	b.set(7)
	require.Equal(t, []byte{0x80, 0x01}, b.appendSSZ(nil))

	full := newBitlist(MaxCommitteeSize)
	for i := range MaxCommitteeSize {
		full.set(i)
	}
	enc := full.appendSSZ(nil)
	require.Len(t, enc, 257)

	for _, n := range []int{0, 1, 7, 8, 9, 100, 2000, 2047, 2048} {
		b := newBitlist(n)
		for i := 0; i < n; i += 3 {
			b.set(i)
		}
		enc := b.appendSSZ(nil)
		require.Len(t, enc, n/8+1)
		got, err := unmarshalBitlist(enc, MaxCommitteeSize)
		require.NoError(t, err)
		require.Equal(t, b, got, "n %d", n)
	}

	for name, in := range map[string][]byte{
		"empty":        nil,
		"no delimiter": {0xff, 0x00},
		"zero":         {0x00},
		"too long":     append(bytes.Repeat([]byte{0xff}, 256), 0x02),
	} {
		_, err := unmarshalBitlist(in, MaxCommitteeSize)
		require.Error(t, err, name)
	}
}

func TestMetadataCodec(t *testing.T) {
	empty := metadata{}.marshal()
	require.Equal(t, []byte{9, 0, 0, 0, 10, 0, 0, 0, 0, 1}, empty)
	md, err := unmarshalMetadata(empty)
	require.NoError(t, err)
	require.Equal(t, 0, md.available.n)
	require.Empty(t, md.requests)
	require.False(t, md.syncMe)

	sync := metadata{syncMe: true}.marshal()
	require.Len(t, sync, 10)
	require.Equal(t, byte(1), sync[8])

	av := newBitlist(MaxCommitteeSize)
	av.set(0)
	av.set(2047)
	full := metadata{available: av}.marshal()
	require.Len(t, full, 9+257)

	in := metadata{available: av, requests: []uint16{0, 5, 2047}, syncMe: true}
	enc := in.marshal()
	require.Len(t, enc, 9+257+6)
	got, err := unmarshalMetadata(enc)
	require.NoError(t, err)
	require.Equal(t, in, got)

	req := metadata{requests: []uint16{1, 2}}.marshal()
	require.Equal(t, []byte{9, 0, 0, 0, 10, 0, 0, 0, 0, 1, 1, 0, 2, 0}, req)
}

func TestMetadataMalformed(t *testing.T) {
	put := func(off0, off1 uint32, sync byte, rest ...byte) []byte {
		b := binary.LittleEndian.AppendUint32(nil, off0)
		b = binary.LittleEndian.AppendUint32(b, off1)
		return append(append(b, sync), rest...)
	}
	cases := map[string][]byte{
		"short":            {9, 0, 0, 0, 10, 0, 0, 0},
		"first offset 8":   put(8, 10, 0, 1, 1),
		"first offset 10":  put(10, 10, 0, 1),
		"first offset max": put(0xffffffff, 10, 0, 1),
		"second < first":   put(9, 8, 0, 1),
		"second > len":     put(9, 11, 0, 1),
		"second max":       put(9, 0xffffffff, 0, 1),
		"bad bool":         put(9, 10, 2, 1),
		"empty bitlist":    put(9, 9, 0, 1, 0),
		"no delimiter":     put(9, 10, 0, 0),
		"bitlist too long": put(9, 9+258, 0, append(bytes.Repeat([]byte{0xff}, 257), 1)...),
		"odd requests":     put(9, 10, 0, 1, 1),
		"too many reqs":    put(9, 10, 0, append([]byte{1}, make([]byte, 2*2049)...)...),
	}
	for name, in := range cases {
		_, err := unmarshalMetadata(in)
		require.Error(t, err, name)
	}
}

func TestPiecesCodec(t *testing.T) {
	const sigSize = 2404
	ps := []Piece{
		{AttesterIndex: 1, Signature: bytes.Repeat([]byte{0xaa}, sigSize)},
		{AttesterIndex: 1 << 40, Signature: bytes.Repeat([]byte{0xbb}, sigSize)},
	}
	enc := marshalPieces(ps, sigSize)
	require.Len(t, enc, 2*(8+sigSize))
	got, err := unmarshalPieces(enc, sigSize)
	require.NoError(t, err)
	require.Equal(t, ps, got)

	got, err = unmarshalPieces(nil, sigSize)
	require.NoError(t, err)
	require.Empty(t, got)

	_, err = unmarshalPieces(enc[:len(enc)-1], sigSize)
	require.Error(t, err)
	_, err = unmarshalPieces(make([]byte, 2049*(8+sigSize)), sigSize)
	require.Error(t, err)
}

func FuzzUnmarshalMetadata(f *testing.F) {
	f.Add(metadata{}.marshal())
	f.Add(metadata{syncMe: true, requests: []uint16{3}}.marshal())
	av := newBitlist(13)
	av.set(12)
	f.Add(metadata{available: av}.marshal())
	f.Add([]byte{9, 0, 0, 0, 10, 0, 0, 0, 0, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		md, err := unmarshalMetadata(b)
		if err != nil {
			return
		}
		require.Equal(t, b, md.marshal())
	})
}

func FuzzUnmarshalPieces(f *testing.F) {
	f.Add(make([]byte, 8+16))
	f.Add([]byte{1, 2, 3})
	f.Fuzz(func(t *testing.T, b []byte) {
		ps, err := unmarshalPieces(b, 16)
		if err != nil {
			return
		}
		require.Equal(t, len(b), len(marshalPieces(ps, 16)))
	})
}
