package js

import (
	"testing"
)

func TestURLConstructor(t *testing.T) {
	s, _, _, err := Start(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()

	// Simple constructor
	_, err = s.Runtime.RunString(`
		var u = new URL("https://example.com/foo?bar=baz#qux");
		if (u.href !== "https://example.com/foo?bar=baz#qux") throw new Error("href: " + u.href);
		if (u.protocol !== "https:") throw new Error("protocol: " + u.protocol);
		if (u.host !== "example.com") throw new Error("host: " + u.host);
		if (u.pathname !== "/foo") throw new Error("pathname: " + u.pathname);
		if (u.search !== "?bar=baz") throw new Error("search: " + u.search);
		if (u.hash !== "#qux") throw new Error("hash: " + u.hash);
	`)
	if err != nil {
		t.Error(err)
	}

	// Base URL
	_, err = s.Runtime.RunString(`
		var u = new URL("bar", "https://example.com/foo/");
		if (u.href !== "https://example.com/foo/bar") throw new Error("base href: " + u.href);
	`)
	if err != nil {
		t.Error(err)
	}

	// Username and Password
	_, err = s.Runtime.RunString(`
		var u = new URL("https://user:pass@example.com");
		if (u.username !== "user") throw new Error("username: " + u.username);
		if (u.password !== "pass") throw new Error("password: " + u.password);
		
		u.username = "newuser";
		u.password = "newpass";
		if (u.href !== "https://newuser:newpass@example.com/") throw new Error("updated href: " + u.href);
	`)
	if err != nil {
		t.Error(err)
	}

	// Origin
	_, err = s.Runtime.RunString(`
		if (new URL("https://example.com").origin !== "https://example.com") throw new Error("origin simple: " + new URL("https://example.com").origin);
		if (new URL("https://example.com:443").origin !== "https://example.com") throw new Error("origin default port: " + new URL("https://example.com:443").origin);
		if (new URL("https://example.com:8443").origin !== "https://example.com:8443") throw new Error("origin non-default port: " + new URL("https://example.com:8443").origin);
		if (new URL("file:///foo").origin !== "null") throw new Error("origin file: " + new URL("file:///foo").origin);
	`)
	if err != nil {
		t.Error(err)
	}
}

func TestURLConstructorUsesHrefFromBaseObject(t *testing.T) {
	s, _, _, err := Start(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()

	_, err = s.Runtime.RunString(`
		var base = { href: "https://example.com/dir/" };
		var u = new URL("file.css", base);
		if (u.href !== "https://example.com/dir/file.css") throw new Error("href: " + u.href);
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestURLSearchParams(t *testing.T) {
	s, _, _, err := Start(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()

	_, err = s.Runtime.RunString(`
		var usp = new URLSearchParams("?a=1&b=2");
		if (usp.get("a") !== "1") throw new Error("get a: " + usp.get("a"));
		if (usp.get("b") !== "2") throw new Error("get b: " + usp.get("b"));
		
		usp.set("a", "3");
		if (usp.get("a") !== "3") throw new Error("set a: " + usp.get("a"));
		
		usp.append("c", "4");
		if (usp.get("c") !== "4") throw new Error("append c: " + usp.get("c"));
		
		if (usp.toString() !== "a=3&b=2&c=4") throw new Error("toString: " + usp.toString());
	`)
	if err != nil {
		t.Error(err)
	}
}

func TestURLSearchParamsIntegration(t *testing.T) {
	s, _, _, err := Start(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()

	_, err = s.Runtime.RunString(`
		var u = new URL("https://example.com/?a=1");
		if (u.searchParams.get("a") !== "1") throw new Error("initial searchParams: " + u.searchParams.get("a"));
		
		u.searchParams.set("b", "2");
		if (u.search !== "?a=1&b=2") throw new Error("live update u.search: " + u.search);
		if (u.href !== "https://example.com/?a=1&b=2") throw new Error("live update u.href: " + u.href);
		
		u.search = "?c=3";
		if (u.searchParams.get("c") !== "3") throw new Error("sync searchParams: " + u.searchParams.get("c"));
		if (u.searchParams.get("a") !== null) throw new Error("sync searchParams cleared old: " + u.searchParams.get("a"));
	`)
	// sort()
	_, err = s.Runtime.RunString(`
		var usp = new URLSearchParams("q=4&a=1&z=3&a=2");
		if (usp.toString() !== "q=4&a=1&z=3&a=2") throw new Error("before sort: " + usp.toString());
		usp.sort();
		if (usp.toString() !== "a=1&a=2&q=4&z=3") throw new Error("after sort: " + usp.toString());
	`)
	if err != nil {
		t.Error(err)
	}

	// object constructor
	_, err = s.Runtime.RunString(`
		var usp = new URLSearchParams({"a": "1", "b": "2"});
		if (usp.get("a") !== "1") throw new Error("object get a: " + usp.get("a"));
		if (usp.get("b") !== "2") throw new Error("object get b: " + usp.get("b"));
	`)
	if err != nil {
		t.Error(err)
	}

	// sequence constructor
	_, err = s.Runtime.RunString(`
		var usp = new URLSearchParams([["a", "1"], ["b", "2"]]);
		if (usp.get("a") !== "1") throw new Error("sequence get a: " + usp.get("a"));
		if (usp.get("b") !== "2") throw new Error("sequence get b: " + usp.get("b"));
	`)
	if err != nil {
		t.Error(err)
	}
}

func TestURLSearchParamsIteration(t *testing.T) {
	s, _, _, err := Start(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()

	_, err = s.Runtime.RunString(`
		var usp = new URLSearchParams("a=1&b=2&a=3");
		var results = [];
		for (var entry of usp) {
			results.push(entry);
		}
		if (results.length !== 3) throw new Error("length: " + results.length);
		if (results[0][0] !== "a" || results[0][1] !== "1") throw new Error("entry 0: " + results[0]);
		if (results[1][0] !== "b" || results[1][1] !== "2") throw new Error("entry 1: " + results[1]);
		if (results[2][0] !== "a" || results[2][1] !== "3") throw new Error("entry 2: " + results[2]);
	`)
	if err != nil {
		t.Error(err)
	}
}
