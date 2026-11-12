package wire

import (
	"fmt"
	"io"
	"net/textproto"
	"testing"
)

func TestArchiveRejectsOutOfRangeOverviewAndBoundsSparsePages(t *testing.T) {
	for _, outside := range []bool{false, true} {
		t.Run(fmt.Sprint(outside), func(t *testing.T) {
			cert, roots := testCertificate(t, false, false)
			address := transcriptServer(t, cert, func(p *textproto.Conn) error {
				if err := p.PrintfLine("200 reader"); err != nil {
					return err
				}
				if err := expectLine(p, "CAPABILITIES"); err != nil {
					return err
				}
				if err := p.PrintfLine("101 list"); err != nil {
					return err
				}
				out := p.DotWriter()
				_, _ = io.WriteString(out, "VERSION 2\nREADER\nOVER\n")
				_ = out.Close()
				if err := expectLine(p, "GROUP spindle.decisions"); err != nil {
					return err
				}
				_ = p.PrintfLine("211 3 100 1000000 spindle.decisions")
				if err := expectLine(p, "OVER 100-163"); err != nil {
					return err
				}
				if outside {
					_ = p.PrintfLine("224 overview")
					out = p.DotWriter()
					_, _ = io.WriteString(out, "164\tsubject\tauthor\tdate\t<bad@test>\n")
					return out.Close()
				}
				return p.PrintfLine("423 no articles in that range")
			})
			page, err := (NNTP{Endpoint: "nntps://" + address, RootCAs: roots}).ArticlesSince(t.Context(), 0, 64)
			if outside {
				if err == nil {
					t.Fatal("out-of-range article accepted")
				}
			} else if err != nil || page.Next != 163 || !page.More || len(page.Articles) != 0 {
				t.Fatal("sparse page did not advance bounded cursor", page, err)
			}
		})
	}
}
