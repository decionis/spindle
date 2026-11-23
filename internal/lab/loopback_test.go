package lab

import (
	"path/filepath"
	"testing"
)

func TestFixturesRefuseNonLoopbackAddress(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:0", "192.0.2.1:0", "example.com:119", "nonsense"} {
		if s, err := StartIRCAt(addr); err == nil {
			s.Close()
			t.Errorf("StartIRCAt(%q) must fail", addr)
		}
		if s, err := StartNewsAt(filepath.Join(t.TempDir(), "n.json"), addr); err == nil {
			s.Close()
			t.Errorf("StartNewsAt(%q) must fail", addr)
		}
	}
}

func TestFixturesRestartOnTheSameAddress(t *testing.T) {
	irc, err := StartIRC()
	if err != nil {
		t.Fatal(err)
	}
	addr := irc.listener.Addr().String()
	irc.Close()
	irc2, err := StartIRCAt(addr)
	if err != nil {
		t.Fatal("restart IRC:", err)
	}
	irc2.Close()

	path := filepath.Join(t.TempDir(), "n.json")
	news, err := StartNews(path)
	if err != nil {
		t.Fatal(err)
	}
	addr = news.listener.Addr().String()
	news.Close()
	news2, err := StartNewsAt(path, addr)
	if err != nil {
		t.Fatal("restart news:", err)
	}
	news2.Close()
}
