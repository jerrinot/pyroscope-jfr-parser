package parser

import (
	"compress/gzip"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func userEventFixture(t *testing.T) []byte {
	t.Helper()
	f, err := os.Open("testdata/user-events.jfr.gz")
	require.NoError(t, err)
	defer f.Close()
	gz, err := gzip.NewReader(f)
	require.NoError(t, err)
	defer gz.Close()
	data, err := io.ReadAll(gz)
	require.NoError(t, err)
	return data
}

// async-profiler 4.6, cpu interval 60s, jfropts=31. The demo worker emits
// four events and a span. The main thread emits one unstructured event.
func TestParseUserEvents(t *testing.T) {
	data := userEventFixture(t)

	p := NewParser(data, Options{})
	var records []string
	var spans int
	for {
		typ, err := p.ParseEvent()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		switch typ {
		case p.TypeMap.T_USER_EVENT:
			e := p.UserEvent
			require.GreaterOrEqual(t, e.StartTime, p.ChunkHeader().StartTicks)
			require.Contains(t, p.UserEventTypes.IDMap, e.Type)
			name := p.UserEventTypes.UserEventType[p.UserEventTypes.IDMap[e.Type]].Name
			require.Contains(t, p.Threads.IDMap, e.EventThread)
			if name != "demo.raw" {
				require.Equal(t, "demo-worker", p.Threads.Thread[p.Threads.IDMap[e.EventThread]].JavaName)
			}
			records = append(records, name+" "+e.Data)
		case p.TypeMap.T_SPAN:
			spans++
			require.Equal(t, "commit", p.Strings.String[p.Strings.IDMap[p.Span.Tag]].String)
		}
	}
	require.Equal(t, 1, spans)
	require.ElementsMatch(t, []string{
		"demo.raw plain text",
		"demo.split table=\"my trades\" rows=15",
		"demo.write table=\"my trades\" rows=10 dur_ns=200000000",
		"demo.write table=café rows=2 dur_ns=50000000",
		"demo.write table=café rows=1 dur_ns=0",
	}, records)
}

// A corrupt length in a payload must never consume the next event.
func TestUserEventBounds(t *testing.T) {
	data := userEventFixture(t)
	p := NewParser(data, Options{})
	_, err := p.ParseEvent()
	require.NoError(t, err)
	for _, record := range [][]byte{{0}, {1, byte(p.TypeMap.T_USER_EVENT)}, {2, 0x80}, {4, 1}, {0x80}} {
		p.buf = record
		p.pos, p.chunkEnd = 0, len(p.buf)
		_, err := p.ParseEvent()
		require.Error(t, err, "record %x", record)
	}
	for _, payload := range [][]byte{nil, {0x80}, {5, 4, 'a'}, {5, 0x80}, {7}} {
		record := []byte{byte(5 + len(payload)), byte(p.TypeMap.T_USER_EVENT), 1, 2, 3}
		p.buf = append(append(record, payload...), 4, 0, 0, 0)
		p.pos, p.chunkEnd = 0, len(p.buf)
		_, err := p.ParseEvent()
		require.Error(t, err, "payload %x", payload)
	}
	for _, tag := range []byte{3, 5} {
		p.buf = []byte{18, byte(p.TypeMap.T_USER_EVENT), 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 2, 3, tag, 3, 'a', 0, 0xff}
		p.pos, p.chunkEnd = 0, len(p.buf)
		typ, err := p.ParseEvent()
		require.NoError(t, err)
		require.Equal(t, p.TypeMap.T_USER_EVENT, typ)
		require.Equal(t, ^uint64(0), p.UserEvent.StartTime)
		require.Equal(t, "a\x00\xff", p.UserEvent.Data)
	}
}

func TestSkipUserEvents(t *testing.T) {
	p := NewParser(userEventFixture(t), Options{SkipUserEvents: true})
	spans := 0
	for {
		typ, err := p.ParseEvent()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		require.NotEqual(t, p.TypeMap.T_USER_EVENT, typ)
		if typ == p.TypeMap.T_SPAN {
			spans++
		}
	}
	require.Equal(t, 1, spans)
	require.Empty(t, p.UserEvent.Data)
}
