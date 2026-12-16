package codegraph

import (
	"reflect"
	"testing"
)

const goSrc = `package main

import (
	"fmt"
	str "strings"
)

type Animal interface {
	Sound() string
	io.Reader
}

type Base struct{ n int }

type Dog struct {
	Base
	*sync.Mutex
}

type ID string

func (d *Dog) Sound() string { return fmt.Sprintf("x") + helper() }

func helper() string { return str.ToUpper("a") }
`

const tsSrc = `import def, { a, b as c } from "./mod";
import * as ns from "lib";
const fs = require("fs");
export interface Shape extends Base<T> { area(): number }
export abstract class Sq extends Poly implements Shape, Other<X> {
  area() { return helper(this.x); }
  static make = () => new Sq();
}
export type Id = string;
function helper(x: number) { return ns.go(x); }
`

const jsSrc = `import React, { useState } from "react";
class A extends React.Component { handle = () => 1; render() { return <div/>; } }
function B() { const [s] = useState(0); return s; }
`

const pySrc = `import os, sys
import a.b as ab
from ..pkg.mod import thing, other as o

class Base: pass

class Child(Base, mod.Mixin):
    def run(self):
        helper(1)
        self.x.go()

def helper(x):
    return os.path.join(x)
`

const rsSrc = `use std::collections::HashMap;
use std::io::{Read, Write as W};
mod inner;

pub trait Shape: Named + Clone { fn area(&self) -> f64; }
struct Sq { s: f64 }
impl Sq { fn new() -> Self { helper(); Self::other() } fn other() {} }
impl<T> Shape for Wrapper<T> { fn area(&self) -> f64 { self.s.sqrt() } }
fn helper() { let m = HashMap::new(); m.insert(1, 2); }
`

const javaSrc = `package p;
import java.util.List;
import java.util.*;
public class T extends Base<String> implements Runnable, Cmp<T> {
  public void run() { helper(); list.add(new Foo()); }
  void helper() {}
  static class Inner {}
}
interface I extends J, K {}
`

func symbolSet(r FileResult) map[string]Symbol {
	m := map[string]Symbol{}
	for _, s := range r.Symbols {
		m[s.Kind+":"+s.Qualified] = s
	}
	return m
}

func hasRef(r FileResult, kind, from, name, recv string) bool {
	for _, x := range r.Refs {
		if x.Kind == kind && x.From == from && x.Name == name && x.Recv == recv {
			return true
		}
	}
	return false
}

func hasImport(r FileResult, want Import) bool {
	for _, i := range r.Imports {
		want.Line = i.Line
		if i == want {
			return true
		}
	}
	return false
}

func TestExtractPerLanguage(t *testing.T) {
	type refWant struct{ kind, from, name, recv string }
	cases := []struct {
		name    string
		lang    Lang
		path    string
		src     string
		symbols []string
		imports []Import
		refs    []refWant
	}{
		{"go", LangGo, "main.go", goSrc,
			[]string{"interface:Animal", "class:Base", "class:Dog", "type:ID", "method:Dog.Sound", "function:helper"},
			[]Import{{Path: "fmt"}, {Path: "strings", Alias: "str"}},
			[]refWant{{RefInherits, "Dog", "Base", ""}, {RefInherits, "Dog", "Mutex", ""}, {RefInherits, "Animal", "Reader", ""},
				{RefCalls, "Dog.Sound", "Sprintf", "fmt"}, {RefCalls, "Dog.Sound", "helper", ""}}},
		{"typescript", LangTypeScript, "a.ts", tsSrc,
			[]string{"interface:Shape", "class:Sq", "method:Sq.area", "method:Sq.make", "type:Id", "function:helper"},
			[]Import{{Path: "./mod", Alias: "def"}, {Path: "./mod", Name: "a"}, {Path: "./mod", Name: "b", Alias: "c"}, {Path: "lib", Alias: "ns"}, {Path: "fs"}},
			[]refWant{{RefInherits, "Shape", "Base", ""}, {RefInherits, "Sq", "Poly", ""}, {RefImplements, "Sq", "Shape", ""},
				{RefImplements, "Sq", "Other", ""}, {RefCalls, "helper", "go", "ns"}}},
		{"tsx", LangTSX, "a.tsx", "export const C = () => <div onClick={go}/>;\nfunction go() {}\nclass K extends R.Component<P> {}\n",
			[]string{"function:C", "function:go", "class:K"}, nil,
			[]refWant{{RefInherits, "K", "Component", ""}}},
		{"javascript", LangJavaScript, "a.jsx", jsSrc,
			[]string{"class:A", "method:A.handle", "method:A.render", "function:B"},
			[]Import{{Path: "react", Alias: "React"}, {Path: "react", Name: "useState"}},
			[]refWant{{RefInherits, "A", "Component", ""}, {RefCalls, "B", "useState", ""}}},
		{"python", LangPython, "a.py", pySrc,
			[]string{"class:Base", "class:Child", "method:Child.run", "function:helper"},
			[]Import{{Path: "os"}, {Path: "sys"}, {Path: "a.b", Alias: "ab"}, {Path: "..pkg.mod", Name: "thing"}, {Path: "..pkg.mod", Name: "other", Alias: "o"}},
			[]refWant{{RefInherits, "Child", "Base", ""}, {RefInherits, "Child", "Mixin", ""}, {RefCalls, "Child.run", "helper", ""}, {RefCalls, "helper", "join", "os.path"}}},
		{"rust", LangRust, "a.rs", rsSrc,
			[]string{"interface:Shape", "class:Sq", "method:Sq.new", "method:Sq.other", "method:Wrapper.area", "function:helper"},
			[]Import{{Path: "std::collections", Name: "HashMap"}, {Path: "std::io", Name: "Read"}, {Path: "std::io", Name: "Write", Alias: "W"}, {Path: "inner"}},
			[]refWant{{RefInherits, "Shape", "Named", ""}, {RefImplements, "Wrapper", "Shape", ""}, {RefCalls, "Sq.new", "helper", ""}, {RefCalls, "helper", "new", "HashMap"}}},
		{"java", LangJava, "T.java", javaSrc,
			[]string{"class:T", "method:T.run", "method:T.helper", "class:T.Inner", "interface:I"},
			[]Import{{Path: "java.util", Name: "List"}, {Path: "java.util"}},
			[]refWant{{RefInherits, "T", "Base", ""}, {RefImplements, "T", "Runnable", ""}, {RefImplements, "T", "Cmp", ""},
				{RefInherits, "I", "J", ""}, {RefCalls, "T.run", "helper", ""}, {RefCalls, "T.run", "add", "list"}, {RefCalls, "T.run", "Foo", ""}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := Extract(tc.lang, tc.path, []byte(tc.src))
			if len(r.Errors) != 0 {
				t.Fatalf("unexpected errors: %v", r.Errors)
			}
			got := symbolSet(r)
			for _, s := range tc.symbols {
				if _, ok := got[s]; !ok {
					t.Errorf("missing symbol %s; have %v", s, r.Symbols)
				}
			}
			for _, i := range tc.imports {
				if !hasImport(r, i) {
					t.Errorf("missing import %+v; have %+v", i, r.Imports)
				}
			}
			for _, w := range tc.refs {
				if !hasRef(r, w.kind, w.from, w.name, w.recv) {
					t.Errorf("missing ref %+v; have %+v", w, r.Refs)
				}
			}
		})
	}
}

func TestExtractSymbolShape(t *testing.T) {
	r := Extract(LangGo, "main.go", []byte(goSrc))
	m := symbolSet(r)
	s := m["method:Dog.Sound"]
	if s.Parent != "Dog" || s.Name != "Sound" || s.StartLine != 22 || s.EndLine != 22 {
		t.Errorf("method symbol = %+v", s)
	}
	if d := m["class:Dog"]; d.StartLine != 15 || d.EndLine != 18 || d.Parent != "" {
		t.Errorf("class symbol = %+v", d)
	}
}

func TestExtractNestedAndMethodKind(t *testing.T) {
	r := Extract(LangPython, "a.py", []byte(pySrc))
	if s := symbolSet(r)["method:Child.run"]; s.Parent != "Child" {
		t.Errorf("method parent = %q", s.Parent)
	}
	r = Extract(LangJava, "T.java", []byte(javaSrc))
	if s := symbolSet(r)["class:T.Inner"]; s.Parent != "T" {
		t.Errorf("nested class parent = %q", s.Parent)
	}
}

func TestExtractJavaWildcardImportBindsNoMember(t *testing.T) {
	r := Extract(LangJava, "T.java", []byte(javaSrc))
	for _, i := range r.Imports {
		if i.Line == 3 && (i.Name != "" || i.Path != "java.util") {
			t.Errorf("wildcard import = %+v", i)
		}
	}
}

func TestExtractUnsupportedLanguageGivesFileOnly(t *testing.T) {
	for _, l := range []Lang{"", "ruby", "markdown"} {
		r := Extract(l, "x.rb", []byte("def f; end\n"))
		if r.Path != "x.rb" || len(r.Symbols)+len(r.Imports)+len(r.Refs)+len(r.Errors) != 0 {
			t.Errorf("lang %q: %+v", l, r)
		}
	}
}

func TestExtractSyntaxErrorIsReportedNotFatal(t *testing.T) {
	src := "package main\n\nfunc ok() {}\n\nfunc broken( {\n\nfunc after() {}\n"
	r := Extract(LangGo, "bad.go", []byte(src))
	if len(r.Errors) == 0 {
		t.Fatal("expected a syntax error to be reported")
	}
	if _, ok := symbolSet(r)["function:ok"]; !ok {
		t.Errorf("symbols before the error were lost: %+v", r.Symbols)
	}
}

func TestExtractIsPure(t *testing.T) {
	for _, tc := range []struct {
		l Lang
		s string
	}{{LangGo, goSrc}, {LangTypeScript, tsSrc}, {LangPython, pySrc}, {LangRust, rsSrc}, {LangJava, javaSrc}} {
		a := Extract(tc.l, "f", []byte(tc.s))
		b := Extract(tc.l, "f", []byte(tc.s))
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s: two extractions differ", tc.l)
		}
	}
}

func TestDetectLang(t *testing.T) {
	want := map[string]Lang{
		"a/b.go": LangGo, "x.TS": LangTypeScript, "x.tsx": LangTSX, "x.mjs": LangJavaScript,
		"x.py": LangPython, "x.rs": LangRust, "X.java": LangJava, "x.rb": "", "Makefile": "",
	}
	for p, l := range want {
		if got := DetectLang(p); got != l {
			t.Errorf("DetectLang(%q) = %q, want %q", p, got, l)
		}
	}
	for _, l := range Languages() {
		if !l.Supported() {
			t.Errorf("%s not supported", l)
		}
		if _, err := loadLang(l); err != nil {
			t.Errorf("loadLang(%s): %v", l, err)
		}
	}
}
