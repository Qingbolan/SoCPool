package mail

import (
	"bufio"
	"context"
	"fmt"
	"github.com/Qingbolan/SoCPool/internal/config"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestSMTPAcceptedAndAmbiguousDATA(t *testing.T) {
	for _, drop := range []bool{false, true} {
		t.Run(fmt.Sprint(drop), func(t *testing.T) {
			listener, e := net.Listen("tcp", "127.0.0.1:0")
			if e != nil {
				t.Fatal(e)
			}
			defer listener.Close()
			messages := make(chan string, 1)
			go func() {
				conn, e := listener.Accept()
				if e != nil {
					return
				}
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(3 * time.Second))
				reader := bufio.NewReader(conn)
				io.WriteString(conn, "220 localhost test SMTP\r\n")
				for {
					line, e := reader.ReadString('\n')
					if e != nil {
						return
					}
					switch {
					case strings.HasPrefix(line, "EHLO"):
						io.WriteString(conn, "250-localhost\r\n250 8BITMIME\r\n")
					case strings.HasPrefix(line, "MAIL"), strings.HasPrefix(line, "RCPT"):
						io.WriteString(conn, "250 OK\r\n")
					case strings.HasPrefix(line, "DATA"):
						io.WriteString(conn, "354 Send data\r\n")
						var body strings.Builder
						for {
							part, e := reader.ReadString('\n')
							if e != nil {
								return
							}
							if part == ".\r\n" {
								break
							}
							body.WriteString(part)
						}
						messages <- body.String()
						if drop {
							return
						}
						io.WriteString(conn, "250 queued\r\n")
					case strings.HasPrefix(line, "QUIT"):
						io.WriteString(conn, "221 Bye\r\n")
						return
					default:
						io.WriteString(conn, "250 OK\r\n")
					}
				}
			}()
			c := &config.Config{Profile: "mock"}
			c.SMTP.Addr = listener.Addr().String()
			c.SMTP.From = "reports@socpool.local"
			unknown, e := New(c).Send(context.Background(), "member@socpool.local", "fixture", "stable-id@socpool.local", "aggregate only")
			if unknown != drop || (e != nil) != drop {
				t.Fatal(unknown, e)
			}
			select {
			case body := <-messages:
				if !strings.Contains(body, "Message-ID: <stable-id@socpool.local>") {
					t.Fatal("unstable message id")
				}
			case <-time.After(time.Second):
				t.Fatal("DATA missing")
			}
		})
	}
}
func TestReportRendererDoesNotIncludeUnrecognizedPrivateFields(t *testing.T) {
	body := Render([]byte(`{"scope":"personal","version":1,"prompt":"private-input-marker","completion":"private-output-marker","stats":{"counts":{}}}`), "https://console.example")
	if strings.Contains(body, "private-") || !strings.Contains(body, "not observed") || !strings.Contains(body, "/#reports") {
		t.Fatal(body)
	}
}
