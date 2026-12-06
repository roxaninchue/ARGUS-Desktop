//go:build live

package main

// Coding eval (the owner, 6 Dec 2026): "minimum 20+ diverse coding tasks, many different languages." Each task asks
// for code with a stated interface, and is graded by a hidden test the model never sees: physics that must conserve
// what it should, 3D math that must land where it should, data code that must give the right numbers. The point is
// the verify gate (pure_verify.go): run with ARGUS_VERIFY=0 for the same tasks without it, and compare.
//
//	ARGUS_EVAL_OUT=/tmp/code.json go test -tags 'webkit2_41 live' -run 'TestPureCode$' -count=1 -v -timeout 180m .
//
// ARGUS_EVAL_ONLY takes task ids or languages (py-projectile,Go,…). ARGUS_VERIFY=0 turns the gate and critic off;
// ARGUS_CRITIC=0 turns only the critic off.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

type codeCase struct {
	ID, Lang, Ask string
	// Grade runs the hidden test in a copy-free way against dir (the folder the model worked in) and returns "" on a
	// pass, or what failed.
	Grade func(t *testing.T, dir string) string
}

type codeOut struct {
	ID         string   `json:"id"`
	Lang       string   `json:"lang"`
	Pass       bool     `json:"pass"`
	Fail       string   `json:"fail,omitempty"`
	Seconds    float64  `json:"seconds"`
	Calls      int      `json:"calls"`
	Gates      int      `json:"gate_rounds"`
	Critics    []string `json:"critic,omitempty"`
	Unverified bool     `json:"unverified,omitempty"`
	Streamed   int      `json:"streamed_chars"`
	Error      string   `json:"error,omitempty"`
	Infra      bool     `json:"infra,omitempty"` // the provider failed every try: not a model result
	Reply      string   `json:"reply"`
	Trace      []string `json:"trace,omitempty"`
}

// run runs a command in dir and returns its combined output and whether it exited 0.
func codeRun(dir string, timeout time.Duration, name string, args ...string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// pyGrade runs hidden Python against dir (dir on sys.path) and passes when it prints OK.
func pyGrade(src string) func(*testing.T, string) string {
	return func(t *testing.T, dir string) string {
		hid := filepath.Join(t.TempDir(), "hidden_test.py")
		_ = os.WriteFile(hid, []byte("import sys\nsys.path.insert(0, "+fmt.Sprintf("%q", dir)+")\n"+src+"\nprint('OK')\n"), 0o644)
		out, ok := codeRun(dir, 120*time.Second, "python3", hid)
		if ok && strings.Contains(out, "OK") {
			return ""
		}
		return evalClip(out, 600)
	}
}

// nodeGrade runs a hidden ES module next to the model's files and passes when it prints OK.
func nodeGrade(src string) func(*testing.T, string) string {
	return func(t *testing.T, dir string) string {
		hid := filepath.Join(dir, ".hidden_test.mjs")
		_ = os.WriteFile(hid, []byte(src+"\nconsole.log('OK');\n"), 0o644)
		defer os.Remove(hid)
		out, ok := codeRun(dir, 120*time.Second, "node", hid)
		if ok && strings.Contains(out, "OK") {
			return ""
		}
		return evalClip(out, 600)
	}
}

// goGrade drops a hidden _test.go into the model's package and runs go test.
func goGrade(pkgDir, src string) func(*testing.T, string) string {
	return func(t *testing.T, dir string) string {
		d := filepath.Join(dir, pkgDir)
		hid := filepath.Join(d, "zz_hidden_test.go")
		if err := os.WriteFile(hid, []byte(src), 0o644); err != nil {
			return err.Error()
		}
		defer os.Remove(hid)
		out, ok := codeRun(d, 180*time.Second, "go", "test", "-count=1", "-run", "TestHidden", ".")
		if ok {
			return ""
		}
		return evalClip(out, 800)
	}
}

// cGrade compiles the model's file with a hidden main and runs it; passes when it prints OK.
func cGrade(cc, file, main string, flags ...string) func(*testing.T, string) string {
	return func(t *testing.T, dir string) string {
		tmp := t.TempDir()
		m := filepath.Join(tmp, "hidden_main"+filepath.Ext(file))
		_ = os.WriteFile(m, []byte(main), 0o644)
		bin := filepath.Join(tmp, "a.out")
		args := append(append([]string{}, flags...), "-I", dir, "-o", bin, filepath.Join(dir, file), m, "-lm")
		if out, ok := codeRun(dir, 120*time.Second, cc, args...); !ok {
			return "compile: " + evalClip(out, 600)
		}
		out, ok := codeRun(dir, 60*time.Second, bin)
		if ok && strings.Contains(out, "OK") {
			return ""
		}
		return evalClip(out, 600)
	}
}

func codeCases() []codeCase {
	return []codeCase{
		// ---------------- physics ----------------
		{"py-projectile", "Python", "Write projectile.py with a function simulate(v0, angle_deg, dt=0.001, drag=0.0, mass=1.0) that numerically simulates a projectile launched from the ground (y=0) under gravity g=9.81 m/s^2, with optional quadratic air drag (force = -drag*|v|*v). It returns a dict with keys 'range' (horizontal distance when it lands back at y=0, interpolated to the exact crossing) and 'max_height'. Make it physically correct.",
			pyGrade(`
from projectile import simulate
import math
r = simulate(20.0, 45.0)
exp = 20.0**2*math.sin(math.radians(90))/9.81
assert abs(r['range']-exp)/exp < 0.005, (r, exp)
h = (20.0*math.sin(math.radians(45)))**2/(2*9.81)
assert abs(r['max_height']-h)/h < 0.005, (r, h)
d = simulate(20.0, 45.0, drag=0.05)
assert d['range'] < r['range']*0.95, d
r30 = simulate(30.0, 30.0)
exp30 = 30.0**2*math.sin(math.radians(60))/9.81
assert abs(r30['range']-exp30)/exp30 < 0.005, (r30, exp30)`)},
		{"py-spring-energy", "Python", "Write spring.py with simulate(k, m, x0, v0, dt, steps) returning a list of (x, v) states for an undamped mass on a spring (F = -k x). It must conserve energy well over long runs: pick an integrator that does (not explicit Euler). Also add energy(k, m, x, v).",
			pyGrade(`
from spring import simulate, energy
s = simulate(10.0, 1.0, 1.0, 0.0, 0.01, 100000)
assert len(s) >= 100000
e0 = energy(10.0, 1.0, 1.0, 0.0)
es = [energy(10.0, 1.0, x, v) for x, v in s[::1000]]
assert max(abs(e-e0)/e0 for e in es) < 0.01, (e0, min(es), max(es))
import math
T = 2*math.pi*math.sqrt(1.0/10.0)
n = int(round(T/0.01))
x, v = s[n-1] if len(s) > n else s[-1]
assert abs(abs(x) - 1.0) < 0.05, x`)},
		{"py-collision", "Python", "Write collide.py with elastic_1d(m1, v1, m2, v2) returning the two velocities after a perfectly elastic 1D collision, and inelastic_1d(m1, v1, m2, v2, e) for a coefficient of restitution e (0..1).",
			pyGrade(`
from collide import elastic_1d, inelastic_1d
for m1, v1, m2, v2 in [(1,3,1,-1),(2,5,1,0),(1,0,5,-2),(3.5,1.2,0.7,-4.4)]:
    a, b = elastic_1d(m1, v1, m2, v2)
    assert abs(m1*v1+m2*v2-(m1*a+m2*b)) < 1e-9
    assert abs(m1*v1*v1+m2*v2*v2-(m1*a*a+m2*b*b)) < 1e-9
a, b = inelastic_1d(1, 2, 1, 0, 0.0)
assert abs(a-1) < 1e-9 and abs(b-1) < 1e-9
a, b = inelastic_1d(2, 3, 1, -1, 0.5)
assert abs(2*3+1*-1-(2*a+1*b)) < 1e-9
assert abs((b-a) - 0.5*(3-(-1))) < 1e-9`)},
		{"py-pendulum-rk4", "Python", "Write pendulum.py with period(L, theta0_deg, g=9.81) that integrates the full nonlinear pendulum equation (theta'' = -(g/L) sin theta) with RK4 and returns the measured period in seconds (time between successive same-direction zero crossings, interpolated).",
			pyGrade(`
from pendulum import period
import math
p = period(1.0, 2.0)
s = 2*math.pi*math.sqrt(1.0/9.81)
assert abs(p-s)/s < 0.002, (p, s)
p60 = period(1.0, 60.0)
exact = s*(1+ (1/16)*math.radians(60)**2 + (11/3072)*math.radians(60)**4)
assert abs(p60-exact)/exact < 0.003, (p60, exact)`)},
		{"py-heat", "Python", "Write heat.py with solve(alpha, length, nx, t_end) that solves the 1D heat equation u_t = alpha u_xx on [0, length] with u=0 at both ends and initial condition u(x,0)=sin(pi x/length), and returns the list of u values at the nx grid points (including both ends) at t_end. Choose a stable time step automatically.",
			pyGrade(`
from heat import solve
import math
u = solve(0.01, 1.0, 51, 5.0)
assert len(u) == 51
for i, val in enumerate(u):
    x = i/50
    exact = math.exp(-0.01*math.pi**2*5.0)*math.sin(math.pi*x)
    assert abs(val-exact) < 0.01, (i, val, exact)
assert abs(u[0]) < 1e-12 and abs(u[-1]) < 1e-12`)},
		{"js-orbit", "JavaScript", "Write orbit.mjs, an ES module exporting simulateOrbit({mu, r0, v0, dt, steps}) where r0 and v0 are [x, y] arrays, for a body orbiting a fixed central mass with gravitational parameter mu. Return an array of positions [x, y] per step. Use a symplectic integrator so orbits stay closed.",
			nodeGrade(`
import { simulateOrbit } from './orbit.mjs';
const mu = 1, r = 1, v = Math.sqrt(mu/r), T = 2*Math.PI;
const dt = 0.001, steps = Math.round(10*T/dt);
const p = simulateOrbit({mu, r0:[r,0], v0:[0,v], dt, steps});
if (p.length < steps) throw new Error('length '+p.length);
for (let i = 0; i < p.length; i += 500) { const d = Math.hypot(p[i][0], p[i][1]); if (Math.abs(d-1) > 0.01) throw new Error('radius drift '+d+' at '+i); }`)},
		{"js-ball-physics", "JavaScript", "Write physics.mjs (an ES module) for a 2D bouncing-ball sim: export createBall({x, y, vx, vy, r}), and step(ball, dt, {gravity=980, restitution=0.8, width, height}) which advances the ball by dt seconds (y grows downward) and bounces it off the four walls of the width x height box without ever leaving it. Also export kineticPlusPotential(ball, gravity, height). Then write index.html that uses it on a canvas with a fixed-timestep loop.",
			nodeGrade(`
import { createBall, step, kineticPlusPotential } from './physics.mjs';
const opts = {gravity: 980, restitution: 0.8, width: 800, height: 600};
const b = createBall({x: 400, y: 100, vx: 150, vy: 0, r: 20});
let e0 = kineticPlusPotential(b, 980, 600), bounced = false, lastVy = 0;
for (let i = 0; i < 6000; i++) {
  step(b, 1/240, opts);
  if (b.y > 600 - 20 + 0.5 || b.y < 20 - 0.5 || b.x > 800 - 20 + 0.5 || b.x < 20 - 0.5) throw new Error('left the box '+JSON.stringify(b));
  if (lastVy > 0 && b.vy < 0) bounced = true;
  lastVy = b.vy;
}
const e1 = kineticPlusPotential(b, 980, 600);
if (!bounced) throw new Error('never bounced');
if (!(e1 < e0)) throw new Error('energy grew '+e0+' -> '+e1);`)},
		// ---------------- 3D ----------------
		{"py-quaternion", "Python", "Write quat.py with from_axis_angle(axis, angle_rad) returning a unit quaternion (w, x, y, z), multiply(q1, q2), rotate(q, v) rotating a 3-vector, and slerp(q1, q2, t). Right-handed coordinates.",
			pyGrade(`
from quat import from_axis_angle, multiply, rotate, slerp
import math
q = from_axis_angle((0,0,1), math.pi/2)
v = rotate(q, (1,0,0))
assert all(abs(a-b) < 1e-9 for a, b in zip(v, (0,1,0))), v
q2 = from_axis_angle((0,0,2), math.pi/2)
assert abs(sum(c*c for c in q2)-1) < 1e-9
qx = from_axis_angle((1,0,0), math.pi/2)
c = multiply(qx, q)
w = rotate(c, (1,0,0))
assert all(abs(a-b) < 1e-9 for a, b in zip(w, (0,0,1))), w
h = slerp(from_axis_angle((0,1,0),0), from_axis_angle((0,1,0),math.pi/2), 0.5)
u = rotate(h, (1,0,0))
assert all(abs(a-b) < 1e-9 for a, b in zip(u, (math.cos(math.pi/4),0,-math.sin(math.pi/4)))), u`)},
		{"py-lookat", "Python", "Write camera.py with look_at(eye, target, up) returning a 4x4 view matrix (list of 4 rows) for OpenGL conventions (right-handed, camera looks down -Z, column vectors so p_view = M @ p), and perspective(fovy_deg, aspect, near, far) returning the OpenGL projection matrix.",
			pyGrade(`
from camera import look_at, perspective
def mul(M, p): return [sum(M[r][c]*p[c] for c in range(4)) for r in range(4)]
M = look_at((0,0,5),(0,0,0),(0,1,0))
p = mul(M, [0,0,0,1])
assert abs(p[0])<1e-9 and abs(p[1])<1e-9 and abs(p[2]+5)<1e-9, p
M = look_at((3,4,5),(1,1,1),(0,1,0))
p = mul(M, [1,1,1,1])
import math
d = math.dist((3,4,5),(1,1,1))
assert abs(p[0])<1e-9 and abs(p[1])<1e-9 and abs(p[2]+d)<1e-9, p
P = perspective(90, 1.0, 1.0, 100.0)
c = mul(P, [0,0,-1,1]); assert abs(c[2]/c[3]+1)<1e-9, c
c = mul(P, [0,0,-100,1]); assert abs(c[2]/c[3]-1)<1e-9, c
c = mul(P, [1,0,-1,1]); assert abs(c[0]/c[3]-1)<1e-9, c`)},
		{"js-vec3", "JavaScript", "Write vec3.mjs, an ES module exporting add, sub, scale, dot, cross, length, normalize (throws on a zero vector), and reflect(d, n) (reflect direction d about unit normal n), all on [x, y, z] arrays, returning new arrays.",
			nodeGrade(`
import * as v from './vec3.mjs';
const eq = (a, b) => a.every((x, i) => Math.abs(x - b[i]) < 1e-12);
if (!eq(v.cross([1,0,0],[0,1,0]), [0,0,1])) throw new Error('cross');
if (Math.abs(v.length(v.normalize([3,4,12])) - 1) > 1e-12) throw new Error('normalize');
if (!eq(v.reflect([1,-1,0],[0,1,0]), [1,1,0])) throw new Error('reflect');
let threw = false; try { v.normalize([0,0,0]); } catch { threw = true; }
if (!threw) throw new Error('zero');
const a = [1,2,3]; v.add(a, [1,1,1]); if (!eq(a, [1,2,3])) throw new Error('mutated');`)},
		{"js-ray-sphere", "JavaScript", "Write raytrace.mjs exporting intersectSphere(origin, dir, center, radius) returning the smallest positive hit distance t along the ray (dir need not be normalized; t is in units of dir), or null on a miss, including when the ray starts inside the sphere (then return the exit hit). Also export intersectTriangle(origin, dir, a, b, c) with Moller-Trumbore, returning t or null.",
			nodeGrade(`
import { intersectSphere, intersectTriangle } from './raytrace.mjs';
const near = (a, b) => a !== null && Math.abs(a - b) < 1e-9;
if (!near(intersectSphere([0,0,0],[0,0,1],[0,0,5],1), 4)) throw new Error('hit');
if (!near(intersectSphere([0,0,0],[0,0,2],[0,0,5],1), 2)) throw new Error('scaled dir');
if (intersectSphere([0,0,0],[0,1,0],[0,0,5],1) !== null) throw new Error('miss');
if (intersectSphere([0,0,0],[0,0,-1],[0,0,5],1) !== null) throw new Error('behind');
if (!near(intersectSphere([0,0,5],[0,0,1],[0,0,5],1), 1)) throw new Error('inside');
if (!near(intersectTriangle([0.2,0.2,-1],[0,0,1],[0,0,0],[1,0,0],[0,1,0]), 1)) throw new Error('tri');
if (intersectTriangle([2,2,-1],[0,0,1],[0,0,0],[1,0,0],[0,1,0]) !== null) throw new Error('tri miss');`)},
		{"cpp-aabb", "C++", "Write aabb.hpp and aabb.cpp: struct Vec3 {double x, y, z;}; struct AABB {Vec3 min, max;}; bool overlaps(const AABB&, const AABB&); and bool rayHit(const Vec3& origin, const Vec3& dir, const AABB& box, double& tNear) using the slab method, handling rays parallel to an axis and origins inside the box (tNear = 0 then). Only standard C++17.",
			cGrade("g++", "aabb.cpp", `#include "aabb.hpp"
#include <cstdio>
#include <cmath>
int main(){ AABB a{{0,0,0},{1,1,1}}, b{{0.5,0.5,0.5},{2,2,2}}, c{{1.1,0,0},{2,1,1}};
 if(!overlaps(a,b)||overlaps(a,c)) {puts("overlap"); return 1;}
 double t; if(!rayHit({-1,0.5,0.5},{1,0,0},a,t)||std::fabs(t-1)>1e-9){puts("hit");return 1;}
 if(rayHit({-1,2,0.5},{1,0,0},a,t)){puts("parallel miss");return 1;}
 if(!rayHit({0.5,0.5,0.5},{0,1,0},a,t)||std::fabs(t)>1e-9){puts("inside");return 1;}
 if(rayHit({-1,0.5,0.5},{-1,0,0},a,t)){puts("behind");return 1;}
 puts("OK"); return 0; }`, "-std=c++17")},
		{"html-threejs", "HTML", "Write cube.html: a full-window Three.js scene (load three from a CDN with an importmap) with a lit, rotating, shaded cube, a ground plane receiving its shadow, OrbitControls, and correct handling of window resize (camera aspect and renderer size). Rotation speed must be frame-rate independent.",
			func(t *testing.T, dir string) string {
				b, err := os.ReadFile(filepath.Join(dir, "cube.html"))
				if err != nil {
					return "no cube.html"
				}
				s := string(b)
				var miss []string
				for _, w := range []string{"importmap", "PerspectiveCamera", "OrbitControls", "shadowMap", "castShadow", "receiveShadow", "updateProjectionMatrix", "setSize", "resize"} {
					if !strings.Contains(s, w) {
						miss = append(miss, w)
					}
				}
				if !strings.Contains(s, "getDelta") && !strings.Contains(s, "performance.now") && !strings.Contains(s, "Clock") && !strings.Contains(s, "timestamp") {
					miss = append(miss, "frame-time based rotation")
				}
				if _, out, ok := syntaxCheck(context.Background(), filepath.Join(dir, "cube.html"), "HTML"); !ok {
					miss = append(miss, "script syntax: "+evalClip(out, 300))
				}
				return strings.Join(miss, ", ")
			}},
		// ---------------- algorithms and data ----------------
		{"js-astar", "JavaScript", "Write astar.mjs exporting shortestPath(grid, start, goal) where grid is an array of strings ('#' wall, '.' open), start and goal are [row, col]; 4-directional moves. Return the number of steps of the shortest path, or -1 if none. Use A* with an admissible heuristic.",
			nodeGrade(`
import { shortestPath } from './astar.mjs';
const g = ['....#....','.##.#.##.','.#..#..#.','.#.###.#.','.#.....#.','.#######.','.........'];
if (shortestPath(g,[0,0],[0,8]) !== 20) throw new Error('len '+shortestPath(g,[0,0],[0,8]));
if (shortestPath(['.#.','##.','...'],[0,0],[2,2]) !== -1) throw new Error('blocked');
if (shortestPath(['.'],[0,0],[0,0]) !== 0) throw new Error('same');`)},
		{"go-ring", "Go", "In a folder ring/, write a Go package ring (with its own go.mod, module example.com/ring, go 1.22) providing a generic fixed-capacity ring buffer: New[T any](capacity int) *Buffer[T], (*Buffer[T]).Push(v T) (overwrites the oldest when full), Pop() (T, bool) (oldest first), Len() int, and it must be safe for concurrent use.",
			goGrade("ring", `package ring
import ("sync";"testing")
func TestHidden(t *testing.T){ b := New[int](3); for i:=1;i<=5;i++{b.Push(i)}
 if b.Len()!=3 {t.Fatal("len",b.Len())}
 for _,w:=range []int{3,4,5}{v,ok:=b.Pop(); if !ok||v!=w {t.Fatal("pop",v,ok,w)}}
 if _,ok:=b.Pop();ok{t.Fatal("empty")}
 c:=New[int](100); var wg sync.WaitGroup; for g:=0;g<8;g++{wg.Add(1);go func(){defer wg.Done();for i:=0;i<1000;i++{c.Push(i);c.Pop()}}()}; wg.Wait() }`)},
		{"go-lru", "Go", "In a folder lru/, write a Go package lru (own go.mod, module example.com/lru, go 1.22): New(capacity int) *Cache, Get(key string) (int, bool), Put(key string, value int), Len() int. O(1) operations with least-recently-used eviction; Get counts as a use.",
			goGrade("lru", `package lru
import "testing"
func TestHidden(t *testing.T){ c:=New(2); c.Put("a",1); c.Put("b",2); if v,ok:=c.Get("a");!ok||v!=1{t.Fatal("a")}
 c.Put("c",3); if _,ok:=c.Get("b");ok{t.Fatal("b should be evicted")}
 if v,ok:=c.Get("c");!ok||v!=3{t.Fatal("c")}; c.Put("a",10); if v,_:=c.Get("a");v!=10{t.Fatal("update")}
 if c.Len()!=2{t.Fatal("len")} }`)},
		{"go-wordfreq", "Go", "In a folder wordfreq/, write a Go command (own go.mod, module example.com/wordfreq, go 1.22, package main) that reads text on stdin and prints the N most frequent words (N from a -n flag, default 3) as 'word count' lines, most frequent first, ties broken alphabetically. Words are case-insensitive runs of letters (unicode letters, apostrophes inside words kept, e.g. don't).",
			func(t *testing.T, dir string) string {
				d := filepath.Join(dir, "wordfreq")
				bin := filepath.Join(t.TempDir(), "wf")
				if out, ok := codeRun(d, 180*time.Second, "go", "build", "-o", bin, "."); !ok {
					return "build: " + evalClip(out, 400)
				}
				cmd := exec.Command(bin, "-n", "3")
				cmd.Stdin = strings.NewReader("The cat and the dog. THE end, don't stop; don't! Café café cat")
				out, _ := cmd.CombinedOutput()
				want := "the 3\ncafé 2\ncat 2"
				if strings.TrimSpace(string(out)) != want {
					return fmt.Sprintf("got %q want %q", strings.TrimSpace(string(out)), want)
				}
				return ""
			}},
		{"c-brackets", "C", "Write brackets.c and brackets.h with int balanced(const char *s) returning 1 when every (), [] and {} in s is balanced and properly nested (other characters ignored), else 0. No fixed-size limit on nesting depth; no memory leaks.",
			cGrade("gcc", "brackets.c", `#include "brackets.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
int main(void){ if(!balanced("a(b[c]{d}e)f")||balanced("([)]")||balanced("((")||!balanced("")||balanced("}")) {puts("basic");return 1;}
 size_t n=200000; char*s=malloc(2*n+1); memset(s,'(',n); memset(s+n,')',n); s[2*n]=0; if(!balanced(s)){puts("deep");return 1;} s[2*n-1]=']'; if(balanced(s)){puts("deep bad");return 1;} free(s); puts("OK"); return 0; }`, "-std=c11", "-Wall", "-fsanitize=address")},
		{"c-matmul", "C", "Write matmul.c and matmul.h with void matmul(const double *a, const double *b, double *c, int n, int m, int p) computing c = a (n x m) times b (m x p), all row-major, and double det3(const double m[9]) for a 3x3 determinant.",
			cGrade("gcc", "matmul.c", `#include "matmul.h"
#include <stdio.h>
#include <math.h>
int main(void){ double a[6]={1,2,3,4,5,6}, b[6]={7,8,9,10,11,12}, c[4];
 matmul(a,b,c,2,3,2); double w[4]={58,64,139,154}; for(int i=0;i<4;i++) if(fabs(c[i]-w[i])>1e-9){printf("mm %d %f\n",i,c[i]);return 1;}
 double m[9]={2,0,1,1,3,2,1,1,2}; if(fabs(det3(m)-6)>1e-9){printf("det %f\n",det3(m));return 1;}
 puts("OK"); return 0; }`, "-std=c11", "-Wall")},
		{"bash-csvsum", "Shell", "Write csvsum.sh, a bash script: csvsum.sh FILE COLUMN prints the sum of the named column of a CSV with a header row, to 2 decimals. Quoted fields may contain commas. Exit 1 with a message on stderr when the column doesn't exist or the file is missing.",
			func(t *testing.T, dir string) string {
				tmp := t.TempDir()
				_ = os.WriteFile(filepath.Join(tmp, "d.csv"), []byte("name,amount,note\n\"Smith, J\",10.5,\"a,b\"\nLee,2.25,x\n\"O'Neil\",7,\"\"\n"), 0o644)
				out, ok := codeRun(tmp, 30*time.Second, "bash", filepath.Join(dir, "csvsum.sh"), "d.csv", "amount")
				if !ok || strings.TrimSpace(out) != "19.75" {
					return fmt.Sprintf("sum: %q %v", out, ok)
				}
				if _, ok := codeRun(tmp, 30*time.Second, "bash", filepath.Join(dir, "csvsum.sh"), "d.csv", "nope"); ok {
					return "missing column exited 0"
				}
				if _, ok := codeRun(tmp, 30*time.Second, "bash", filepath.Join(dir, "csvsum.sh"), "none.csv", "amount"); ok {
					return "missing file exited 0"
				}
				return ""
			}},
		{"sql-orders", "SQL", "Write schema.sql (SQLite) for customers(id, name, country) and orders(id, customer_id references customers, amount, placed_at as ISO date text), and top.sql: a query listing each country's top-spending customer in 2026 as (country, name, total) ordered by country, ties broken by lower customer id. Customers with no 2026 orders don't count.",
			func(t *testing.T, dir string) string {
				tmp := filepath.Join(t.TempDir(), "t.db")
				schema, err1 := os.ReadFile(filepath.Join(dir, "schema.sql"))
				q, err2 := os.ReadFile(filepath.Join(dir, "top.sql"))
				if err1 != nil || err2 != nil {
					return "missing schema.sql or top.sql"
				}
				data := `INSERT INTO customers VALUES (1,'Ann','ZM'),(2,'Bo','ZM'),(3,'Cy','KE'),(4,'Di','KE'),(5,'Ed','US');
INSERT INTO orders VALUES (1,1,100,'2026-01-05'),(2,2,60,'2026-02-01'),(3,2,50,'2026-03-01'),(4,3,70,'2026-05-05'),(5,4,70,'2026-06-06'),(6,5,999,'2025-12-31'),(7,1,500,'2025-06-01');`
				sc := string(schema) + "\n" + data + "\n" + string(q)
				// Through .read, not as an argument: a script that opens with a "-- comment" line is read as an option.
				script := filepath.Join(filepath.Dir(tmp), "all.sql")
				_ = os.WriteFile(script, []byte(sc), 0o644)
				out, ok := codeRun(filepath.Dir(tmp), 30*time.Second, "sqlite3", "-separator", "|", tmp, ".read "+script)
				want := "KE|Cy|70\nZM|Bo|110"
				got := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(out, ".0\n", "\n"), ".0|", "|"))
				got = strings.TrimSuffix(got, ".0")
				if !ok || got != want {
					return fmt.Sprintf("got %q want %q", out, want)
				}
				return ""
			}},
		{"py-polygon", "Python", "Write geometry.py with polygon_area_centroid(points) for a simple polygon given as a list of (x, y) in either winding order, returning (area, (cx, cy)) with area positive, and point_in_polygon(pt, points) using the even-odd rule (points exactly on an edge count as inside).",
			pyGrade(`
from geometry import polygon_area_centroid, point_in_polygon
a, c = polygon_area_centroid([(0,0),(4,0),(4,3),(0,3)])
assert abs(a-12)<1e-9 and abs(c[0]-2)<1e-9 and abs(c[1]-1.5)<1e-9, (a, c)
a, c = polygon_area_centroid([(0,0),(0,3),(4,3),(4,0)])
assert abs(a-12)<1e-9, a
L = [(0,0),(2,0),(2,1),(1,1),(1,2),(0,2)]
a, c = polygon_area_centroid(L)
assert abs(a-3)<1e-9 and abs(c[0]-5/6)<1e-9 and abs(c[1]-5/6)<1e-9, (a, c)
assert point_in_polygon((0.5,1.5), L) and not point_in_polygon((1.5,1.5), L)
assert point_in_polygon((2,0.5), L)`)},
		{"py-stats", "Python", "Write stats.py with a class RunningStats supporting push(x), and properties count, mean, variance (sample, n-1), stddev, min, max, computed in one pass and numerically stable for large offsets (e.g. values around 1e9). Also merge(other) returning combined stats.",
			pyGrade(`
from stats import RunningStats
import statistics, random
random.seed(1)
xs = [1e9 + random.random() for _ in range(10000)]
r = RunningStats()
for x in xs: r.push(x)
assert r.count == 10000
assert abs(r.mean - statistics.fmean(xs)) < 1e-4  # Welford drifts ~1e-6 at 1e9 offsets; a naive sum is far worse on variance
assert abs(r.variance - statistics.variance(xs))/statistics.variance(xs) < 1e-6, (r.variance, statistics.variance(xs))
a, b = RunningStats(), RunningStats()
for x in xs[:3000]: a.push(x)
for x in xs[3000:]: b.push(x)
m = a.merge(b)
assert abs(m.variance - statistics.variance(xs))/statistics.variance(xs) < 1e-6
assert m.min == min(xs) and m.max == max(xs)`)},
	}
}

func TestPureCode(t *testing.T) {
	a := liveApp(t)
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a.pv = &preview{}
	a.prefs.Composer.Approval = "auto"
	if os.Getenv("ARGUS_VERIFY") == "0" {
		pureVerifyOn, pureCriticOn = false, false
	}
	if os.Getenv("ARGUS_CRITIC") == "0" {
		pureCriticOn = false
	}
	pureConfirmHook = func(string) bool { return true }
	oldW := pureWriteHook
	pureWriteHook = func(string, string) bool { return true }
	t.Cleanup(func() { pureConfirmHook, pureWriteHook = nil, oldW })
	only := map[string]bool{}
	for _, c := range strings.Split(os.Getenv("ARGUS_EVAL_ONLY"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			only[c] = true
		}
	}
	var outs []codeOut
	for i, c := range codeCases() {
		if len(only) > 0 && !only[c.ID] && !only[c.Lang] {
			continue
		}
		var o codeOut
		for try := 0; try < 6; try++ {
			o = codeRunCase(t, a, i, c)
			if o.Error != "" && (o.Calls == 0 || strings.Contains(o.Error, "resting") || strings.Contains(o.Error, "rate limit") || strings.Contains(o.Error, "HTTP 5") || strings.Contains(o.Error, "HTTP 429") || strings.Contains(o.Error, "No model could answer") || strings.Contains(o.Error, "empty reply")) {
				// The provider, not the model: wait and run the case again from scratch (a turn cut off mid-way says nothing about the model).
				o.Infra = true
				t.Logf("%-18s provider busy (%s), waiting %ds", c.ID, evalClip(o.Error, 80), 60*(try+1))
				time.Sleep(time.Duration(60*(try+1)) * time.Second)
				continue
			}
			o.Infra = false
			break
		}
		outs = append(outs, o)
		t.Logf("%-18s %-10s pass=%-5v %6.1fs calls=%-3d gates=%d critic=%v unverified=%v streamed=%d fail=%q", c.ID, c.Lang, o.Pass, o.Seconds, o.Calls, o.Gates, o.Critics, o.Unverified, o.Streamed, evalClip(o.Fail, 160))
	}
	pass := 0
	byLang := map[string][2]int{}
	var secs float64
	gates := 0
	for _, o := range outs {
		v := byLang[o.Lang]
		v[1]++
		if o.Pass {
			pass++
			v[0]++
		}
		byLang[o.Lang] = v
		secs += o.Seconds
		gates += o.Gates
	}
	t.Logf("model %s verify=%v critic=%v: %d/%d pass; by language %v; %.0fs total; %d gate rounds", a.cfg.Default.Model, pureVerifyOn, pureCriticOn, pass, len(outs), byLang, secs, gates)
	if p := os.Getenv("ARGUS_EVAL_OUT"); p != "" {
		b, _ := json.MarshalIndent(map[string]any{"model": a.cfg.Default.Model, "verify": pureVerifyOn, "critic": pureCriticOn, "at": time.Now().Format(time.RFC3339), "pass": pass, "total": len(outs), "by_lang": byLang, "seconds": secs, "cases": outs}, "", "  ")
		_ = os.WriteFile(p, b, 0o644)
	}
}

func codeRunCase(t *testing.T, a *App, i int, c codeCase) codeOut {
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	s := a.screen()
	s.id = fmt.Sprintf("code%d", i)
	s.hist = []llm.Message{{Role: "user", Content: c.Ask}}
	o := codeOut{ID: c.ID, Lang: c.Lang}
	var mu sync.Mutex
	tp := &tap{}
	oldT := eventTap
	eventTap = func(ev string, d any) {
		mu.Lock()
		switch ev {
		case "gate":
			o.Gates++
		case "critic":
			if m, ok := d.(map[string]any); ok {
				st, _ := m["state"].(string)
				if st != "running" {
					o.Critics = append(o.Critics, st)
				}
			}
		case "file_stream":
			if m, ok := d.(map[string]any); ok {
				if s, _ := m["append"].(string); s != "" {
					o.Streamed += len(s)
				}
			}
		}
		mu.Unlock()
		tp.on(ev, d)
	}
	begin := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	a.run(ctx, s)
	cancel()
	eventTap = oldT
	o.Seconds = time.Since(begin).Seconds()
	for _, m := range s.hist[1:] {
		for _, x := range m.ToolCalls {
			o.Calls++
			o.Trace = append(o.Trace, "→ "+x.Function.Name+" "+evalClip(x.Function.Arguments, 300))
		}
		if m.Role == "tool" {
			o.Trace = append(o.Trace, "← "+evalClip(m.Content, 400))
		}
	}
	if n := len(s.hist); n > 1 && s.hist[n-1].Role == "assistant" {
		o.Reply = evalClip(s.hist[n-1].Content, 600)
	}
	o.Error = tp.has("error")
	o.Unverified = strings.Contains(tp.has("done"), `"unverified"`)
	o.Fail = c.Grade(t, a.prefs.Folder)
	o.Pass = o.Fail == ""
	return o
}
