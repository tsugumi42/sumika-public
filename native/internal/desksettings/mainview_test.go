package desksettings

import "testing"

func TestMainViewRoundTrip(t *testing.T) {
	s := New(newDir(t))
	if got, err := s.MainView(); err != nil || got != MainViewWorkbench {
		t.Fatalf("default: %q %v", got, err)
	}
	if err := s.SetAutoReceive(true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMainView(MainViewWorkbench); err != nil {
		t.Fatal(err)
	}
	if got, err := New(s.Dir()).MainView(); err != nil || got != MainViewWorkbench {
		t.Fatalf("round trip: %q %v", got, err)
	}
	if got, err := New(s.Dir()).AutoReceive(); err != nil || !got {
		t.Fatalf("other setting lost: %v %v", got, err)
	}
	// 旧配置文件里的 "mainView": "legacy" 必须静默兼容为 workbench 且不报错。
	writeFile(t, s, `{"mainView":"legacy","autoReceive":true}`)
	if got, err := s.MainView(); err != nil || got != MainViewWorkbench {
		t.Fatalf("legacy compat: %q %v", got, err)
	}
	if err := s.SetMainView("unknown"); err == nil {
		t.Fatal("invalid view accepted")
	}
	writeFile(t, s, `{"mainView":"unknown"}`)
	if got, err := s.MainView(); err == nil || got != MainViewWorkbench {
		t.Fatalf("invalid value: %q %v", got, err)
	}
	writeFile(t, s, `{"mainView":123}`)
	if got, err := s.MainView(); err == nil || got != MainViewWorkbench {
		t.Fatalf("non-string value: %q %v", got, err)
	}
}
