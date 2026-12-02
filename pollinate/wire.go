package pollinate

import (
	"encoding/binary"
	"errors"
	"math/bits"
)

const (
	// MaxCommitteeSize is MAX_VALIDATORS_PER_COMMITTEE. It limits the bitlist and the lists.
	MaxCommitteeSize = 2048

	objectIDSize      = 136
	metadataFixedSize = 9
)

// syncObjectID is SYNC_OBJECT_ID. A sync request uses it as the objectID.
var syncObjectID = []byte{0xDF, 0x80, 0xAD, 0x52}

var (
	errObjectID = errors.New("pollinate: bad object id")
	errMetadata = errors.New("pollinate: bad metadata")
	errBitlist  = errors.New("pollinate: bad bitlist")
	errPieces   = errors.New("pollinate: bad pieces")
)

// Checkpoint is the phase0 Checkpoint container.
type Checkpoint struct {
	Epoch uint64
	Root  [32]byte
}

// AttestationData is the phase0 AttestationData container.
type AttestationData struct {
	Slot            uint64
	Index           uint64
	BeaconBlockRoot [32]byte
	Source          Checkpoint
	Target          Checkpoint
}

// ObjectID is PollinateObjectID: the attestations of one committee for one AttestationData.
type ObjectID struct {
	CommitteeIndex uint64
	Data           AttestationData
}

// Piece is PollinatePiece. A piece and its ObjectID give one SingleAttestation.
type Piece struct {
	AttesterIndex uint64
	Signature     []byte
}

func (id ObjectID) marshal() []byte {
	b := make([]byte, 0, objectIDSize)
	b = binary.LittleEndian.AppendUint64(b, id.CommitteeIndex)
	b = binary.LittleEndian.AppendUint64(b, id.Data.Slot)
	b = binary.LittleEndian.AppendUint64(b, id.Data.Index)
	b = append(b, id.Data.BeaconBlockRoot[:]...)
	b = binary.LittleEndian.AppendUint64(b, id.Data.Source.Epoch)
	b = append(b, id.Data.Source.Root[:]...)
	b = binary.LittleEndian.AppendUint64(b, id.Data.Target.Epoch)
	b = append(b, id.Data.Target.Root[:]...)
	return b
}

func unmarshalObjectID(b []byte) (ObjectID, error) {
	if len(b) != objectIDSize {
		return ObjectID{}, errObjectID
	}
	u64 := func() uint64 {
		v := binary.LittleEndian.Uint64(b)
		b = b[8:]
		return v
	}
	root := func() (r [32]byte) {
		copy(r[:], b)
		b = b[32:]
		return r
	}
	var id ObjectID
	id.CommitteeIndex = u64()
	id.Data.Slot = u64()
	id.Data.Index = u64()
	id.Data.BeaconBlockRoot = root()
	id.Data.Source.Epoch = u64()
	id.Data.Source.Root = root()
	id.Data.Target.Epoch = u64()
	id.Data.Target.Root = root()
	return id, nil
}

// bitlist holds n bits. Bit i is bit i%8 of byte i/8, as in SSZ.
type bitlist struct {
	n    int
	bits []byte
}

func newBitlist(n int) bitlist {
	return bitlist{n: n, bits: make([]byte, (n+7)/8)}
}

func (b bitlist) get(i int) bool {
	return i >= 0 && i < b.n && b.bits[i/8]&(1<<(i%8)) != 0
}

func (b bitlist) set(i int) {
	b.bits[i/8] |= 1 << (i % 8)
}

func (b bitlist) clear(i int) {
	b.bits[i/8] &^= 1 << (i % 8)
}

func (b bitlist) or(o bitlist) {
	for i := range min(len(b.bits), len(o.bits)) {
		b.bits[i] |= o.bits[i]
	}
}

func (b bitlist) count() int {
	c := 0
	for _, x := range b.bits {
		c += bits.OnesCount8(x)
	}
	return c
}

func (b bitlist) appendSSZ(dst []byte) []byte {
	start := len(dst)
	dst = append(dst, b.bits...)
	if b.n%8 == 0 {
		return append(dst, 1)
	}
	dst[start+b.n/8] |= 1 << (b.n % 8)
	return dst
}

func unmarshalBitlist(b []byte, limit int) (bitlist, error) {
	if len(b) == 0 || b[len(b)-1] == 0 {
		return bitlist{}, errBitlist
	}
	n := (len(b)-1)*8 + bits.Len8(b[len(b)-1]) - 1
	if n > limit {
		return bitlist{}, errBitlist
	}
	out := newBitlist(n)
	copy(out.bits, b)
	if n%8 != 0 {
		out.clear(n)
	}
	return out, nil
}

// metadata is PollinateMetadata. An available with n == 0 is not used.
type metadata struct {
	available bitlist
	requests  []uint16
	syncMe    bool
}

func (m metadata) marshal() []byte {
	availSize := m.available.n/8 + 1
	b := make([]byte, metadataFixedSize, metadataFixedSize+availSize+2*len(m.requests))
	binary.LittleEndian.PutUint32(b[0:], metadataFixedSize)
	binary.LittleEndian.PutUint32(b[4:], uint32(metadataFixedSize+availSize))
	if m.syncMe {
		b[8] = 1
	}
	b = m.available.appendSSZ(b)
	for _, r := range m.requests {
		b = binary.LittleEndian.AppendUint16(b, r)
	}
	return b
}

func unmarshalMetadata(b []byte) (metadata, error) {
	var m metadata
	if len(b) < metadataFixedSize {
		return m, errMetadata
	}
	off0 := uint64(binary.LittleEndian.Uint32(b[0:]))
	off1 := uint64(binary.LittleEndian.Uint32(b[4:]))
	if off0 != metadataFixedSize || off1 < off0 || off1 > uint64(len(b)) {
		return m, errMetadata
	}
	switch b[8] {
	case 0:
	case 1:
		m.syncMe = true
	default:
		return m, errMetadata
	}
	av, err := unmarshalBitlist(b[off0:off1], MaxCommitteeSize)
	if err != nil {
		return m, err
	}
	m.available = av
	reqs := b[off1:]
	if len(reqs)%2 != 0 || len(reqs)/2 > MaxCommitteeSize {
		return m, errMetadata
	}
	if len(reqs) > 0 {
		m.requests = make([]uint16, len(reqs)/2)
		for i := range m.requests {
			m.requests[i] = binary.LittleEndian.Uint16(reqs[2*i:])
		}
	}
	return m, nil
}

func marshalPieces(ps []Piece, sigSize int) []byte {
	b := make([]byte, 0, len(ps)*(8+sigSize))
	for _, p := range ps {
		b = binary.LittleEndian.AppendUint64(b, p.AttesterIndex)
		b = append(b, p.Signature...)
	}
	return b
}

func unmarshalPieces(b []byte, sigSize int) ([]Piece, error) {
	size := 8 + sigSize
	if len(b)%size != 0 || len(b)/size > MaxCommitteeSize {
		return nil, errPieces
	}
	if len(b) == 0 {
		return nil, nil
	}
	out := make([]Piece, len(b)/size)
	for i := range out {
		e := b[i*size : (i+1)*size : (i+1)*size]
		out[i] = Piece{AttesterIndex: binary.LittleEndian.Uint64(e), Signature: e[8:]}
	}
	return out, nil
}
