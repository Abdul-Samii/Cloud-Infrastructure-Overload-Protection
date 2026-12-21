"""Sequential Linux calibration. Run from the project root on a single host."""
import argparse
import csv
import hashlib
import json
import os
import platform
import random
import select
import subprocess as sp
import time
from pathlib import Path
from statistics import mean

from metrics import analyze

CAPS = (1,4,8,16,32,64,128)
SEEDS = (1,2,3)
ADDR = "127.0.0.1:18106"
BIN = Path("bin")
CHILD = {"C":"stream", "D":"echo"}
PLAN = dict(workers=8, procs=2, budget_ms=250, clients=128, warmup=15, seconds=60,
            calibration_seeds=[1,2,3,4,5], evaluation_seeds=list(range(101,111)),
            alpha=.2, caps=list(CAPS), normal=.5, overload=1.25, normal_success=.99,
            max_depth_growth=2, ipc_us=250000, lag_limit_us=5000)


def write(path, obj):
    tmp = path.with_suffix(".tmp")
    tmp.write_text(json.dumps(obj, indent=2, sort_keys=True, allow_nan=False)+"\n")
    tmp.replace(path)


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def machine():
    limits = {}
    here = Path("/sys/fs/cgroup")
    group = next(line[3:] for line in Path("/proc/self/cgroup").read_text().splitlines()
                 if line.startswith("0::"))
    for part in Path(group.lstrip("/")).parts:
        here /= part
        for key in ("cpu.max", "memory.max"):
            if (here/key).exists():
                limits.setdefault(key, []).append((here/key).read_text().strip())
    return dict(kernel=platform.release(), arch=platform.machine(),
                os=platform.freedesktop_os_release()["PRETTY_NAME"],
                affinity=len(os.sched_getaffinity(0)), cgroup_limits=limits,
                ram_bytes=os.sysconf("SC_PHYS_PAGES")*os.sysconf("SC_PAGE_SIZE"))


def capacity(probe, mode):
    # Find the first failing bracket, then refine at integer requests/s.
    step = 20 if mode == "wait" else 8
    high = 100 if mode == "wait" else 16
    low = 0
    while probe(high):
        low, high = high, high+step
        if high>400:
            raise RuntimeError("no failing bracket in safe rate range")
    while high-low>1:
        mid=(low+high)//2
        if probe(mid):
            low=mid
        else:
            high=mid
    if not low:
        raise RuntimeError("no sustainable rate")
    return low


def choose(scores):
    viable=[cap for cap in CAPS if min(scores[cap]["normal"])>=PLAN["normal_success"]]
    if not viable:
        raise RuntimeError("no cap meets normal success")
    return max(viable,key=lambda cap:(mean(scores[cap]["overload"]),-cap))


class Study:
    def __init__(self, root, stop, revision):
        self.root=root
        self.stop=stop
        root.mkdir(parents=True,exist_ok=True)
        self.host=machine()
        self.revision=revision
        self.binaries={name:sha(BIN/name) for name in ("server","load","stream","echo")}
        self.env=dict(os.environ,GOMAXPROCS="2")
        identity=dict(plan=PLAN, host=self.host, revision=revision, binaries=self.binaries,
                      boot_digest=sha(Path("/proc/sys/kernel/random/boot_id")),
                      scripts={n:sha(Path(__file__).with_name(n)) for n in ("calibrate.py","metrics.py")})
        path=root/"plan.json"
        if path.exists() and json.loads(path.read_text())!=identity:
            raise RuntimeError("plan, binaries or host changed; start a fresh run directory")
        write(path,identity)
        self.schedules={}

    def attempt(self,d,policy,cap,seed,rate,seconds,warmup,prior,margin,*,scenario='stationary',budget=250,burst=0,scale=100):
        cmd=[BIN/"server","-addr",ADDR,"-workers","8","-cap",str(cap),"-policy",policy,
             "-cpu-units",str(self.units),"-prior-us",str(prior),"-margin-us",str(margin)]
        if policy in CHILD:
            cmd.extend(["-child",BIN/CHILD[policy],"-ipc-us",str(PLAN["ipc_us"])])
            cmd.extend(["-scale-percent",str(scale)])
        flags=["-burst-rate",str(burst)]
        if scenario in ("mixed","slowdown"):
            flags.append("-"+scenario)
        server=sp.Popen(cmd,env=self.env,stderr=sp.PIPE,text=True)
        try:
            if not select.select([server.stderr],[],[],5)[0] or "listening on" not in server.stderr.readline():
                raise RuntimeError("server failed to start")
            load=sp.run([BIN/"load","-addr",ADDR,"-out",d,"-seed",str(seed),"-rate",str(rate),
                         "-seconds",str(seconds),"-warmup",str(warmup),"-budget-ms",str(budget),"-clients","128",*flags],
                        capture_output=True,text=True,timeout=seconds+warmup+25)
            died=server.poll() is not None
        finally:
            server.terminate()
            usage=None
            deadline=time.monotonic()+5
            while server.returncode is None:
                pid,code,usage=os.wait4(server.pid,os.WNOHANG)
                if pid:
                    server.returncode=os.waitstatus_to_exitcode(code)
                    break
                if time.monotonic()>deadline:
                    server.kill()
                    server.wait()
                    raise RuntimeError("server failed to stop")
                time.sleep(.01)
            status=server.returncode
            server.stderr.close()
        if not (d/"manifest.json").exists():
            raise RuntimeError("no manifest: "+load.stderr[:180])
        m=json.loads((d/"manifest.json").read_text())
        m.update(revision=self.revision, machine=self.host, scenario=scenario,
                 hypothesis="calibration: FIFO capacity and static cap selection",
                 server_exit=status, generator_exit=load.returncode)
        if scenario!="stationary":
            m["hypothesis"]="paired on-time goodput and waste under overload, normal-load and class regressions"
        if usage is not None:
            m["service_cpu_seconds"]=usage.ru_utime+usage.ru_stime
            m["service_peak_rss_kib"]=usage.ru_maxrss
        if died or status or load.returncode:
            m["exit_state"]="invalid"
            if died or status:
                m["invalid_reasons"].append("unexpected server exit")
        for key,value in m["binary_digests"].items():
            if value!=self.binaries[CHILD[policy] if key=="child" else key]:
                raise RuntimeError("binary mismatch")
        if m["policy"]!=policy or m["limits"]["capacity"]!=cap or m["work_mode"]!=self.mode:
            raise RuntimeError("configuration mismatch")
        if policy in CHILD and m["limits"]["ipc_timeout_us"] != PLAN["ipc_us"]:
            raise RuntimeError("IPC timeout mismatch")
        m["requests_sha256"]=sha(d/"requests.csv")
        write(d/"manifest.json",m)
        metrics=analyze(d)
        write(d/"metrics.json",metrics)
        return metrics

    def run(self,tag,policy,cap,seed,rate,prior=60000,margin=5000,smoke=False):
        if seed not in PLAN["calibration_seeds"]:
            raise ValueError("reserved seed")
        seconds,warmup=(3,1) if smoke else (60,15)
        label=f"{self.mode}-{tag}-{policy}-{cap}-{seed}-{rate}"
        for attempt in range(1,4):
            d=self.root/f"{label}-{attempt}"
            if (d/"metrics.json").exists():
                manifest=json.loads((d/"manifest.json").read_text())
                if sha(d/"requests.csv")!=manifest["requests_sha256"]:
                    raise ValueError("raw data changed")
                metrics=analyze(d)
            elif d.exists():
                continue
            else:
                if time.monotonic()+seconds+warmup+35>self.stop:
                    raise RuntimeError("time limit reached before "+label)
                print("START",d.name,flush=True)
                try:
                    metrics=self.attempt(d,policy,cap,seed,rate,seconds,warmup,prior,margin)
                except ValueError as exc:
                    print("INVALID",d.name,exc,flush=True)
                    if "policy failure" in str(exc) or "generator" in str(exc):
                        raise
                    continue
            with (d/"requests.csv").open() as f:
                schedule=hashlib.sha256()
                for r in csv.DictReader(f):
                    schedule.update(f'{r["scheduled_us"]},{r["class"]},{r["deadline_us"]}\n'.encode())
            key=(seed,rate,seconds)
            if self.schedules.setdefault(key,schedule.digest())!=schedule.digest():
                raise ValueError("unpaired schedule")
            print("OK",d.name,"success",round(metrics["success"],5),"miss",round(metrics["misses"],5),
                  "depth_delta",round(metrics["backlog_delta"],2),flush=True)
            return metrics,d
        raise RuntimeError("three invalid or interrupted attempts: "+label)

    def calibrate(self,mode):
        self.mode=mode
        unitfile=self.root/(mode+"-units.json")
        if not unitfile.exists():
            units=int(sp.check_output([BIN/"server","-calibrate-cpu"],env=self.env)) if mode=="cpu" else 0
            write(unitfile,units)
        self.units=json.loads(unitfile.read_text())
        for seed in (4,5):
            for policy in "ABCD":
                self.run("smoke",policy,128 if policy in "AC" else 4,seed,
                         100 if mode=="wait" else 16,smoke=True)
        grid={}
        def probe(rate):
            trials=[self.run("capacity","A",128,s,rate)[0] for s in SEEDS]
            passed=all(t["success"]>=.99 and t["backlog_delta"]<=2 for t in trials)
            grid[rate]=dict(passed=passed,success=[t["success"] for t in trials],
                            depth_growth=[t["backlog_delta"] for t in trials])
            write(self.root/(mode+"-grid.json"),grid)
            return passed
        c0=capacity(probe,mode)
        print("C0",mode,c0,flush=True)
        normal=max(1,round(c0*.5))
        overload=round(c0*1.25)
        scores={cap:dict(normal=[],overload=[]) for cap in CAPS}
        for seed in SEEDS:
            order=list(CAPS)
            random.Random(seed).shuffle(order)
            for cap in order:
                for phase,rate in [("normal",normal),("overload",overload)]:
                    result,_=self.run(phase,"B",cap,seed,rate)
                    scores[cap][phase].append(result["success" if phase=="normal" else "goodput"])
        best=choose(scores)
        # Fit the prior using completed FIFO work only. Estimate a margin
        # from measured positive queue underprediction in calibration C.
        samples=[]
        for seed in SEEDS:
            _,d=self.run("capacity","A",128,seed,c0)
            with (d/"requests.csv").open() as f:
                samples.extend(int(r["busy_us"]) for r in csv.DictReader(f)
                               if r["phase"]=="measure" and r["reason"]=="OK")
        prior=max(1,round(mean(samples)))
        pilot,_=self.run("fit","C",128,4,overload,prior,5000)
        margin=max(0,pilot["wait_error_us"]["p95"])
        for policy in "DACB":
            self.run("validate",policy,128 if policy in "AC" else best,5,overload,prior,margin)
        result=dict(mode=mode,cpu_units=self.units,c0=c0,normal=normal,overload=overload,
                    grid=grid,scores=scores,static_cap=best,prior_us=prior,margin_us=margin)
        write(self.root/(mode+"-selection.json"),result)
        print("SELECTED",mode,c0,best,prior,margin,flush=True)
        return result


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--out",type=Path,required=True)
    p.add_argument("--revision",required=True)
    p.add_argument("--minutes",type=int,default=270,choices=range(1,301),metavar="1..300")
    args=p.parse_args()
    study=Study(args.out,time.monotonic()+args.minutes*60,args.revision)
    selected=[study.calibrate(mode) for mode in ("wait","cpu")]
    freeze=dict(plan=PLAN,host=study.host,revision=study.revision,binaries=study.binaries,selected=selected)
    write(args.out/"frozen.json",freeze)
    print("FREEZE",json.dumps(freeze,sort_keys=True),flush=True)
