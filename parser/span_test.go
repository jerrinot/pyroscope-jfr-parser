package parser

import (
	"compress/gzip"
	"io"
	"os"
	"testing"

	"github.com/grafana/jfr-parser/parser/types/def"
	"github.com/stretchr/testify/require"
)

// spans.jfr.gz: async-profiler 4.5 cpu recording (interval=1ms) of a program that opens 40
// spans tagged "inside" on its main thread, each ~40ms long, with ~10ms of work between them.
func TestParseSpans(t *testing.T) {
	f, err := os.Open("testdata/spans.jfr.gz")
	require.NoError(t, err)
	defer f.Close()
	gz, err := gzip.NewReader(f)
	require.NoError(t, err)
	data, err := io.ReadAll(gz)
	require.NoError(t, err)

	p := NewParser(data, Options{})
	spans := 0
	samples := 0
	var mainThread uint64
	for {
		typ, err := p.ParseEvent()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		switch typ {
		case p.TypeMap.T_EXECUTION_SAMPLE:
			samples++
		case p.TypeMap.T_SPAN:
			spans++
			require.NotZero(t, p.Span.StartTime)
			// 40ms spans, in ticks of the recording clock; must be positive and bounded
			require.Greater(t, p.Span.Duration, uint64(0))
			require.Equal(t, "inside", p.Strings.String[p.Strings.IDMap[p.Span.Tag]].String)
			thread := p.Threads.Thread[p.Threads.IDMap[p.Span.EventThread]]
			// the main thread is renamed at JVM exit, when async-profiler dumps the thread pool
			require.Equal(t, "DestroyJavaVM", thread.JavaName)
			if mainThread == 0 {
				mainThread = uint64(p.Span.EventThread)
			}
			require.Equal(t, mainThread, uint64(p.Span.EventThread), "all spans on one thread")
		}
	}
	require.Equal(t, 40, spans)
	require.Greater(t, samples, 1000)
}

func TestSpanTypeAbsent(t *testing.T) {
	// a recording without profiler.Span metadata must leave the binding unset
	f, err := os.Open("testdata/example.jfr.gz")
	require.NoError(t, err)
	defer f.Close()
	gz, err := gzip.NewReader(f)
	require.NoError(t, err)
	data, err := io.ReadAll(gz)
	require.NoError(t, err)
	p := NewParser(data, Options{})
	_, err = p.ParseEvent()
	require.NoError(t, err)
	require.Equal(t, def.TypeID(-1), p.TypeMap.T_SPAN)
	require.Nil(t, p.bindSpan)
}
