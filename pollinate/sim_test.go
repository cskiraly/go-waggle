package pollinate

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/marcopolo/simnet"
	"github.com/stretchr/testify/require"
)

type simParams struct {
	nodes int // Subscribed nodes. They have the indexes 0 to nodes-1.
	// pubOnly nodes do not subscribe. Each connects to pubOnlyPeers random subscribed nodes.
	pubOnly      int
	pubOnlyPeers int
	degree       int
	objects      int
	committee    int
	// owner gives the node that publishes the attestation.
	owner    func(obj, pos int) int
	valDelay time.Duration
	cfg      Config
	links    linkFunc
	latency  latencyFunc
	seed     uint64
	limit    time.Duration // Virtual time limit.
	expired  *atomic.Bool  // Wall clock limit. Can be nil.
}

type sim struct {
	t   *testing.T
	sp  simParams
	tn  *testNet
	ids []ObjectID
	t0  time.Time
}

type simResult struct {
	complete int
	elapsed  time.Duration
	delays   []time.Duration // Over all (subscribed node, attestation) pairs, without own attestations.
	total    Stats
}

func randomGraph(rng *rand.Rand, n, d int) [][2]int {
	var pairs [][2]int
	for a := range n {
		for b := a + 1; b < n; b++ {
			pairs = append(pairs, [2]int{a, b})
		}
	}
	rng.Shuffle(len(pairs), func(i, j int) { pairs[i], pairs[j] = pairs[j], pairs[i] })
	deg := make([]int, n)
	var edges [][2]int
	for _, e := range pairs {
		if deg[e[0]] < d && deg[e[1]] < d {
			edges = append(edges, e)
			deg[e[0]]++
			deg[e[1]]++
		}
	}
	return edges
}

func newSim(t *testing.T, sp simParams) *sim {
	rng := rand.New(rand.NewPCG(sp.seed, 1))
	total := sp.nodes + sp.pubOnly
	tn := newTestNet(t, total, sp.links, sp.latency)
	s := &sim{t: t, sp: sp, tn: tn}
	sizes := make(map[ObjectID]int)
	for o := range sp.objects {
		id := testObjectID(uint64(o))
		s.ids = append(s.ids, id)
		sizes[id] = sp.committee
	}
	for i := range total {
		want := 0
		if i < sp.nodes {
			want = sp.objects * sp.committee
		}
		tn.startPollinate(i, sp.cfg, newTestApp(sizes, sp.cfg.SignatureSize, sp.valDelay, want), i < sp.nodes)
	}
	edges := randomGraph(rng, sp.nodes, sp.degree)
	for k := range sp.pubOnly {
		for _, m := range rng.Perm(sp.nodes)[:sp.pubOnlyPeers] {
			edges = append(edges, [2]int{sp.nodes + k, m})
		}
	}
	tn.connect(edges)
	return s
}

func (s *sim) run() simResult {
	s.t0 = time.Now()
	for o, id := range s.ids {
		for pos := range s.sp.committee {
			s.tn.nodes[s.sp.owner(o, pos)].publish(id, pos)
		}
	}
	deadline := s.t0.Add(s.sp.limit)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var res simResult
wait:
	for _, nd := range s.tn.nodes[:s.sp.nodes] {
		for {
			select {
			case <-nd.app.done:
				res.complete++
				continue wait
			case <-tick.C:
				if time.Now().After(deadline) || (s.sp.expired != nil && s.sp.expired.Load()) {
					break wait
				}
			}
		}
	}
	for i, nd := range s.tn.nodes {
		addStats(&res.total, nd.p.Stats())
		if i >= s.sp.nodes {
			continue
		}
		nd.app.mu.Lock()
		for _, id := range s.ids {
			for pos, at := range nd.app.got[id] {
				if at.IsZero() || nd.app.own[id][pos] {
					continue
				}
				d := at.Sub(s.t0)
				res.delays = append(res.delays, d)
				res.elapsed = max(res.elapsed, d)
			}
		}
		nd.app.mu.Unlock()
	}
	slices.Sort(res.delays)
	return res
}

func addStats(dst *Stats, s Stats) {
	for k := range NumKinds {
		dst.Sent[k].Msgs += s.Sent[k].Msgs
		dst.Sent[k].Bytes += s.Sent[k].Bytes
		dst.Received[k].Msgs += s.Received[k].Msgs
		dst.Received[k].Bytes += s.Received[k].Bytes
	}
	dst.PiecesSent += s.PiecesSent
	dst.PiecesReceived += s.PiecesReceived
	dst.Duplicates += s.Duplicates
	dst.DuplicateBytes += s.DuplicateBytes
	dst.RequestsSent += s.RequestsSent
	dst.RequestExpiries += s.RequestExpiries
	dst.PiecesForwarded += s.PiecesForwarded
	dst.PiecesPublished += s.PiecesPublished
	dst.Invalid += s.Invalid
}

func metaSent(s Stats) Traffic {
	var t Traffic
	for _, k := range []Kind{KindAvailable, KindRequests, KindSync} {
		t.Msgs += s.Sent[k].Msgs
		t.Bytes += s.Sent[k].Bytes
	}
	return t
}

func (r simResult) pct(q float64) time.Duration {
	if len(r.delays) == 0 {
		return 0
	}
	return r.delays[int(q*float64(len(r.delays)-1))]
}

func mb(b int64) string {
	return fmt.Sprintf("%.2fMB", float64(b)/1e6)
}

func (r simResult) log(t *testing.T, nodes int) {
	t.Helper()
	s := r.total
	meta := metaSent(s)
	all := meta.Bytes + s.Sent[KindPieces].Bytes
	t.Logf("complete %d/%d nodes, last arrival %s", r.complete, nodes, r.elapsed)
	t.Logf("arrival delay p50=%s p90=%s p99=%s max=%s (%d pairs)", r.pct(0.5), r.pct(0.9), r.pct(0.99), r.pct(1), len(r.delays))
	t.Logf("bytes sent total=%s metadata=%s (available=%s requests=%s sync=%s) pieces=%s", mb(all), mb(meta.Bytes),
		mb(s.Sent[KindAvailable].Bytes), mb(s.Sent[KindRequests].Bytes), mb(s.Sent[KindSync].Bytes), mb(s.Sent[KindPieces].Bytes))
	t.Logf("msgs sent available=%d requests=%d sync=%d pieces=%d", s.Sent[KindAvailable].Msgs, s.Sent[KindRequests].Msgs,
		s.Sent[KindSync].Msgs, s.Sent[KindPieces].Msgs)
	t.Logf("pieces sent=%d received=%d duplicates=%d (%s) requested=%d expiries=%d forwarded=%d published=%d invalid=%d",
		s.PiecesSent, s.PiecesReceived, s.Duplicates, mb(s.DuplicateBytes), s.RequestsSent, s.RequestExpiries,
		s.PiecesForwarded, s.PiecesPublished, s.Invalid)
}

// Share of nodes in each region in percent, and one-way latency between regions in ms.
// Copied from waggle/attestation_test.go: us-east, us-west, europe, tokyo, singapore, sydney.
var (
	regionShare   = [6]int{25, 10, 35, 12, 10, 8}
	regionLatency = [6][6]time.Duration{
		{5, 33, 40, 75, 110, 100},
		{33, 5, 70, 50, 85, 70},
		{40, 70, 5, 115, 80, 140},
		{75, 50, 115, 5, 35, 55},
		{110, 85, 80, 35, 5, 45},
		{100, 70, 140, 55, 45, 5},
	}
)

func assignRegions(n int, rng *rand.Rand) []int {
	regions := make([]int, 0, n)
	for r, share := range regionShare {
		for range n * share / 100 {
			regions = append(regions, r)
		}
	}
	for len(regions) < n {
		regions = append(regions, 2)
	}
	rng.Shuffle(len(regions), func(i, j int) { regions[i], regions[j] = regions[j], regions[i] })
	return regions
}

type e2eParams struct {
	nodes, vals, degree int
	seed                uint64
	valDelay            time.Duration
	homeUp, homeDown    int // Mbit/s. Supernodes have 1024/1024.
	wall                time.Duration
	cfg                 Config
}

func envInt(t *testing.T, name string, def int) int {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	require.NoError(t, err, name)
	return n
}

func envDur(t *testing.T, name string, def time.Duration) time.Duration {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	require.NoError(t, err, name)
	return d
}

func runE2E(t *testing.T, ep e2eParams) {
	committee := ep.nodes * ep.vals
	require.LessOrEqual(t, committee, MaxCommitteeSize)
	var expired atomic.Bool
	wall := time.AfterFunc(ep.wall, func() { expired.Store(true) })
	defer wall.Stop()
	start := time.Now()
	t.Logf("nodes=%d vals/node=%d committee=%d degree=%d seed=%d valDelay=%s home=%d/%d Mbit/s super=1024/1024 Mbit/s requestTimeout=%s",
		ep.nodes, ep.vals, committee, ep.degree, ep.seed, ep.valDelay, ep.homeUp, ep.homeDown, ep.cfg.RequestTimeout)

	synctest.Test(t, func(t *testing.T) {
		rng := rand.New(rand.NewPCG(ep.seed, 2))
		regions := assignRegions(ep.nodes, rng)
		super := make([]bool, ep.nodes)
		for _, i := range rng.Perm(ep.nodes)[:ep.nodes*20/100] {
			super[i] = true
		}
		links := func(i int) simnet.NodeBiDiLinkSettings {
			up, down := ep.homeUp, ep.homeDown
			if super[i] {
				up, down = 1024, 1024
			}
			return simnet.NodeBiDiLinkSettings{
				Uplink:   simnet.LinkSettings{BitsPerSecond: up * simnet.Mibps},
				Downlink: simnet.LinkSettings{BitsPerSecond: down * simnet.Mibps},
			}
		}
		latency := func(a, b int) time.Duration { return regionLatency[regions[a]][regions[b]] * time.Millisecond }
		s := newSim(t, simParams{
			nodes:     ep.nodes,
			degree:    min(ep.degree, ep.nodes-1),
			objects:   1,
			committee: committee,
			owner:     func(_, pos int) int { return pos / ep.vals },
			valDelay:  ep.valDelay,
			cfg:       ep.cfg,
			links:     links,
			latency:   latency,
			seed:      ep.seed,
			limit:     time.Minute,
			expired:   &expired,
		})
		res := s.run()
		res.log(t, ep.nodes)
		if res.complete < ep.nodes {
			t.Errorf("%d of %d nodes did not get all attestations (wall limit hit: %t)", ep.nodes-res.complete, ep.nodes, expired.Load())
		}
	})
	t.Logf("wall time %s", time.Since(start).Round(time.Millisecond))
}

func TestE2ESmall(t *testing.T) {
	for _, bw := range []struct{ up, down int }{{25, 50}, {50, 100}} {
		t.Run(fmt.Sprintf("home-%d-%d", bw.up, bw.down), func(t *testing.T) {
			runE2E(t, e2eParams{nodes: 20, vals: 10, degree: 8, seed: 1, homeUp: bw.up, homeDown: bw.down, wall: 5 * time.Minute, cfg: DefaultConfig()})
		})
	}
}
