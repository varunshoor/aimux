"""Exercise real tmux key tables with four local stand-ins. No API requests."""
import base64, json, sys, os, pathlib, pty, shlex, shutil, subprocess, tempfile, time, threading
from concurrent.futures import ThreadPoolExecutor

sys.stdout.reconfigure(line_buffering=True)

root = pathlib.Path(__file__).resolve().parent
tmp = tempfile.TemporaryDirectory()
base = pathlib.Path(tmp.name)
installed = base/".local/bin"
installed.mkdir(parents=True)
binary = shutil.copy2(root/"bin/aimux", str(installed/"aimux"))
env = os.environ.copy()
for k in ("TMUX", "TMUX_PANE", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES"):
    env.pop(k, None)
env.update(XDG_CONFIG_HOME=str(base/"config"), XDG_DATA_HOME=str(base/"data"),GIT_CONFIG_GLOBAL=os.devnull,HOME=str(base), CLAUDE_CONFIG_DIR=str(base/".claude"), CODEX_HOME=str(base/".codex"), TERM="xterm-256color", SHELL="/bin/sh", PATH=str(base)+":"+str(installed)+":"+env["PATH"])
# Exercise the supplied compatibility settings independently of the host.
for key in ("ANTHROPIC_API_KEY","OPENAI_API_KEY","GEMINI_API_KEY","OPENCODE_API_KEY","CODEX_API_KEY","ANTHROPIC_AUTH_TOKEN","GROK_API_KEY","XAI_API_KEY"):
    env[key]="fixture-only"
config=base/"config/aimux/config.toml"
config.parent.mkdir(parents=True)
config.write_text((root/"config.example.toml").read_text())
# A real PTY with bracketed paste and a mock composer. Record the bytes
# received by a parked agent, including the single submit keystroke.
received=base/"received"
(base/"osascript").write_text('#!/bin/sh\ncat > "$HOME/notification-script"\nprintf "%s %s\\n" "$2" "$3" >> "$HOME/notifications"\n')
(base/"osascript").chmod(0o700)
(base/"receiver.py").write_text(r"""
import os, pathlib, tty
tty.setraw(0)
os.write(1,b'\x1b[?2004h')
def draw(text):
    os.write(1,("\033[2J\033[H› "+text).encode())
draw("unsent draft")
while True:
    data=os.read(0,32768)
    if not data: break
    if data==b'!': draw(""); continue
    if data==b'~': draw("\033[2mAsk Codex to do anything\033[0m\r\033[2C"); continue
    if data==b'?': draw("waiting for approval"); continue
    with (pathlib.Path.home()/"received").open("ab") as out: out.write(data)
""")
review="First finding\n\n"+("Read & verify → test\n"*1500)+"Last finding"
(base/"agy-result.json").write_text(json.dumps(dict(event="result",result=dict(status="SUCCESS",response=review,usage=dict(total_tokens=1337))))+"\n")
for provider in ("claude", "codex", "opencode", "agy", "grok"):
    stub = base/provider
    stub.write_text('#!/bin/sh\ncase "$1" in exec|run|-p|--sandbox) case "$*" in *fail-test-job*) echo "test failure" >&2; exit 1;; *slow*) echo $$ > .worker-pid; exec sleep 25;; esac; echo "$AIMUX_TEST_PROJECT: delegated by ${0##*/}: $*"; exit 0;; esac\necho "running $AIMUX_TEST_PROJECT ${0##*/} $$ in $PWD"\necho "flags $*"\necho "› Fix the parser"\necho "• Working (esc to interrupt)"\nread line\nif [ "$line" = "empty-screen" ]; then printf "\\033[2J\\033[HReady\\n"; read line; fi\n')
    stub.write_text(stub.read_text().replace("read line\nif", 'read line\nwhile [ -n "$line" ] && [ "$line" != "empty-screen" ]; do printf "\\033[2J\\033[H%s\\n" "$line"; read line || exit; done\nif'))
    stub.write_text(stub.read_text().replace('do printf','do if [ "$line" = "receiver" ]; then exec python3 "$HOME/receiver.py"; fi; printf'))
    stub.write_text(stub.read_text().replace('*fail-test-job*)',"""*progress-test*)
        echo '{"type":"item.started","item":{"type":"command_execution","command":"git status"}}'
        echo '{"type":"item.completed","item":{"type":"file_change","changes":[{"path":"parser.go"}]}}'
        sleep 3
        echo '{"type":"item.completed","item":{"type":"agent_message","text":"Parser verified"}}'
        exit 0;; *fail-test-job*)"""))
    if provider=="codex":
        stub.write_text(stub.read_text().replace("#!/bin/sh\n", "#!/bin/sh\nif [ \"$1\" = --help ]; then echo '  --no-daemon'; exit; fi\n"))
    if provider=="claude":
        stub.write_text(stub.read_text().replace("#!/bin/sh\n", """#!/bin/sh
if [ "$1" = -p ]; then
    case "$*" in
        *auth-test*)
            echo "connector warning" >&2
            echo '{"type":"result","is_error":true,"result":"HTTP 401 Invalid API key"}'
            exit 1;;
        *billing-opt-in*) test "$ANTHROPIC_API_KEY" = fixture-only || exit 2;;
        *) test -z "${ANTHROPIC_API_KEY+x}" || exit 3;;
    esac
fi
"""))
    if provider=="agy":
        stub.write_text(stub.read_text().replace("*progress-test*)", """*retired-model*)
        echo '{"event":"result","result":{"status":"ERROR","error":"Model unavailable"}}'
        exit 1;; *agy-events*)
        echo '{"event":"init","init":{"tools":["run_command"]}}'
        echo '{"event":"step_update","step_update":{"step_type":"tool","tool_name":"run_command","tool_info":{"parameters":{"CommandLine":"git status"},"output":"private"}}}'
        sleep 1
        cat "$HOME/agy-result.json"
        exit 0;; *progress-test*)"""))
        stub.write_text(stub.read_text().replace("#!/bin/sh\n","#!/bin/sh\nif [ \"$1\" = models ]; then test -z \"$TMUX_PANE\" || exit 42; printf 'mock-high\\tMock High\\nretired-model\\tRetired\\n'; exit; fi\n"))
    if provider=="opencode":
        stub.write_text(stub.read_text().replace("#!/bin/sh\n", """#!/bin/sh
if [ "$1" = api ]; then
    echo '{"data":[{"providerID":"vendor","id":"sample","variants":[{"id":"high"}]}]}'
    exit
fi
"""))
        stub.write_text(stub.read_text().replace("#!/bin/sh\n","#!/bin/sh\nif [ \"$1\" = models ]; then echo vendor/sample; exit; fi\n"))
    if provider=="grok":
        stub.write_text(stub.read_text().replace("#!/bin/sh\n", "#!/bin/sh\nif [ \"$1\" = models ]; then printf 'Available models:\\n  * grok-mock (Grok Mock)\\n'; exit; fi\n"))
    stub.write_text(stub.read_text().replace("#!/bin/sh\n", """#!/bin/sh
if [ "$1" != "a b" ]; then
case "$*" in
    *billing-opt-in*) ;;
    *) test -z "${ANTHROPIC_API_KEY+x}" || exit 21;;
esac
test -z "${OPENAI_API_KEY+x}${GEMINI_API_KEY+x}${CODEX_API_KEY+x}${OPENCODE_API_KEY+x}${GROK_API_KEY+x}${XAI_API_KEY+x}" || exit 22
fi
case "$*" in
    "auth status --json") echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty"}'; exit 0;;
    "login status") echo "Logged in using ChatGPT" >&2; exit 0;;
    "login --status") echo "Signed in"; exit 0;;
    "auth list --standalone") echo "vendor oauth"; exit 0;;
    "whoami --format json") echo '{"status":"authenticated","isAuthenticated":true}'; exit 0;;
esac
"""))
    stub.chmod(0o700)
project = base/'project one'
project.mkdir()
def git(*args):
    return subprocess.check_output(["git","-C",str(project),*args],env=env,text=True).strip()
git("init","-q")
(project/"notes").write_text("original")
git("add","notes")
git("-c","user.name=Test","-c","user.email=test@example.invalid","commit","-qm","start")
(project/"notes").write_text("changed")
(project/"new file").write_text("extra")
(base/".claude").mkdir()
(base/".claude/history.jsonl").write_text(json.dumps(dict(display="Resume billing task",sessionId="test-345",timestamp=1900000000000,project=str(project)))+"\n")
cmd = ["tmux", "-S", str(base/"test.sock"), "-f", "/dev/null"]
def tm(*args):
    return subprocess.check_output(cmd+list(args),env=env,text=True).strip()
def field(fmt, target="one:aimux"):
    return tm("display-message","-pt",target,"#{"+fmt+"}")
def wait(check, expected):
    for _ in range(150):
        result = check()
        if result == expected: return
        time.sleep(.05)
    raise AssertionError((expected,result))
def preview(window="one:aimux"):
    return tm("list-panes","-t",window,"-f","#{@aimux_provider}","-F","#{pane_id}")
def active():
    return tm("list-panes","-t","one:aimux","-f","#{@aimux_provider}","-F","#{@aimux_provider}")
def check_focus(window="one:aimux"):
    assert field("pane_id",window)==field("@aimux_sidebar",window),"launch stole sidebar focus"
def press(*keys):
    tm("send-keys","-K",*keys)
    time.sleep(.23 if len(keys)==1 and len(keys[0])==1 else .12)
def launch(key, name):
    press(key)
    wait(active,name)
    check_focus()
    wait(lambda: "running one "+name in tm("capture-pane","-p","-t",preview()), True)
def open_window():
    tm("send-keys","-t","one:nvim","aimux","Enter")
stream=bytearray()
def drain(fd,output):
    try:
        while data:=os.read(fd,4096): output.extend(data)
    except OSError:
        pass

def connect(pane):
    proc=subprocess.Popen([binary,"mcp"],env=dict(env,TMUX=str(base/"test.sock")+","+field("pid",pane)+",0",TMUX_PANE=pane),
                          stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True)
    def request(method,params,updates=None):
        if updates is not None:
            params["_meta"]={"progressToken":"watch-1"}
        proc.stdin.write(json.dumps(dict(jsonrpc="2.0",method=method,id=1,params=params))+"\n")
        proc.stdin.flush()
        while True:
            reply=json.loads(proc.stdout.readline())
            if reply.get("method")!="notifications/progress":
                return reply["result"]
            progress=reply["params"]
            assert updates is not None and progress["progressToken"]=="watch-1"
            assert progress["progress"]==len(updates)+1
            updates.append(progress["message"])
    init=request("initialize",dict(protocolVersion="2025-06-18",capabilities={},clientInfo=dict(name="smoke",version="1")))
    assert 'provider="codex"' in init["instructions"] and "agent_spawn" in init["instructions"]
    proc.stdin.write(json.dumps(dict(jsonrpc="2.0",method="notifications/initialized"))+"\n")
    tools={t["name"]:t for t in request("tools/list",{})["tools"]}
    assert len(tools)==22 and {"swarm_"+x for x in ("spawn","add","status","wait","results","cancel","dismiss")}<=tools.keys()
    assert {"agent_models","agent_dismiss"}<=tools.keys()
    for name in ("agent_spawn","agent_retry","swarm_spawn","swarm_add"):
        assert "mock-high" in tools[name]["description"] and "agent_models" in tools[name]["description"]
    assert {"session_list","session_send","session_inbox"}<=tools.keys()
    schema=tools["agent_spawn"]["inputSchema"]
    assert "label" in schema["properties"] and "label" not in schema["required"]
    schema=tools["swarm_spawn"]["inputSchema"]
    assert "label" in schema["properties"] and "label" not in schema["required"]
    def call(name,fail=False,updates=None,**kw):
        res=request("tools/call",dict(name=name if name.startswith(("swarm_","session_")) else "agent_"+name,arguments=kw),updates)
        assert bool(res.get("isError"))==fail,res
        return res["content"][0]["text"] if fail else res.get("structuredContent")
    return proc,call

def standalone():
    # Run the outside-tmux entry point on a PTY against its own empty server.
    wrapper=base/"standalone"
    wrapper.mkdir()
    server=[shutil.which("tmux"),"-S",str(base/"auto.sock"),"-f","/dev/null"]
    shim=wrapper/"tmux"
    shim.write_text('#!/bin/sh\nexec '+shlex.join(server)+' "$@"\n')
    shim.chmod(0o700)
    runtime=dict(env,PATH=str(wrapper)+":"+env["PATH"])
    alias=base/"alias"
    alias.symlink_to(project,target_is_directory=True)
    output=bytearray()
    def query(*args):
        return subprocess.run(server+list(args),env=runtime,text=True,capture_output=True).stdout.strip()
    def attach(cwd,*args):
        master,slave=pty.openpty()
        process=subprocess.Popen([binary,*args],cwd=cwd,env=runtime,stdin=slave,stdout=slave,stderr=slave)
        os.close(slave)
        def read():
            try:
                while chunk:=os.read(master,4096): output.extend(chunk)
            except OSError:
                pass
            finally:
                os.close(master)
        threading.Thread(target=read,daemon=True).start()
        wait(lambda:bool(query("list-clients","-F","#{client_name}")) or process.poll() is not None,True)
        assert process.poll() is None,bytes(output[-500:])
        return process
    try:
        proc=attach(project)
        wait(lambda:bool(query("list-panes","-a","-f","#{@aimux_provider}","-F","#{pane_id}")),True)
        session=query("list-sessions","-F","#{session_name}")
        assert session.startswith("aimux-project-one-"),session
        def get(fmt):
            return query("display-message","-pt",session+":aimux","#{"+fmt+"}")
        side=get("@aimux_sidebar")
        wait(lambda:"Ctrl+C detach" in query("capture-pane","-pt",side),True)
        assert side and get("@aimux_project") and get("pane_current_path")==str(project.resolve()), (side,get("@aimux_project"),get("pane_current_path"))
        def agents():
            return query("list-panes","-a","-f","#{@aimux_provider}","-F","#{pane_id} #{pane_pid}")
        original=agents()
        assert len(original.splitlines())==1
        query("send-keys","-t",side,"C-c")
        assert proc.wait(timeout=5)==0 and agents()==original
        proc=attach(alias,"open")
        assert get("@aimux_sidebar")==side and agents()==original
        query("detach-client","-s",session)
        assert proc.wait(timeout=5)==0
        old_pid=query("display-message","-pt",side,"#{pane_pid}")
        proc=attach(project,"reload")
        wait(lambda:query("display-message","-pt",side,"#{pane_pid}")!=old_pid,True)
        wait(lambda:"Ctrl+C detach" in query("capture-pane","-pt",side),True)
        assert agents()==original
        query("send-keys","-t",side,"q")
        wait(lambda:b"Quit AIMux in" in output,True)
        query("send-keys","-t",side,"y")
        assert proc.wait(timeout=5)==0
        wait(lambda:query("list-sessions","-F","#{session_name}"),"")
        print("PASS standalone launch, Ctrl+C detach, symlink reattach, reload, quit to shell")

        # A user-created window must keep its owning session alive after q.
        proc=attach(project)
        wait(lambda:bool(agents()),True)
        side=get("@aimux_sidebar")
        wait(lambda:"Ctrl+C detach" in query("capture-pane","-pt",side),True)
        console=query("new-window","-dP","-F","#{pane_id}","-t",session+":","-n","console","/bin/sh","-i")
        assert console.startswith("%")
        output.clear()
        query("send-keys","-t",side,"q")
        wait(lambda:b"Quit AIMux in" in output,True)
        query("send-keys","-t",side,"y")
        wait(lambda:query("list-panes","-s","-t",session,"-F","#{pane_id}"),console)
        assert proc.poll() is None
        query("detach-client","-s",session)
        assert proc.wait(timeout=5)==0
        proc=attach(project)
        wait(lambda:bool(agents()),True)
        assert get("@aimux_sidebar").startswith("%") and get("@aimux_sidebar")!=side and query("display-message","-pt",console,"#{pane_id}")==console
        query("detach-client","-s",session)
        assert proc.wait(timeout=5)==0
        print("PASS standalone quit and reopen preserve user-created windows")
    except Exception:
        print("standalone output",bytes(output[:200]),query("list-panes","-a","-F","#{session_name} #{window_name} #{pane_id} #{pane_current_command} #{@aimux_project}"))
        raise
    finally:
        query("kill-server")

def messaging():
    # Two independent stdio connections, two real PTYs, one AIMux owner.
    tm("new-session","-d","-s","mail","-n","aimux","-c",str(project),binary,"sidebar")
    wait(lambda:field("@aimux_active","mail:aimux"),"claude-1")
    claude=preview("mail:aimux")
    side=field("@aimux_sidebar","mail:aimux")
    tm("send-keys","-t",side,"d")
    wait(lambda:field("@aimux_active","mail:aimux"),"codex-1")
    codex=preview("mail:aimux")
    procs=[]
    try:
        for pane in [claude,codex]:
            wait(lambda:"Working" in tm("capture-pane","-pt",pane),True)
            tm("send-keys","-t",pane,"receiver","Enter")
            wait(lambda:"unsent draft" in tm("capture-pane","-pt",pane),True)
        p,ask=connect(codex)
        procs.append(p)
        p,answer=connect(claude)
        procs.append(p)
        listing=ask("session_list")
        sender=listing["self"]
        peer,=listing["sessions"]
        assert sender["name"]=="codex-1" and peer["name"]=="claude-1",listing
        assert answer("session_list")==dict(self=peer,sessions=[sender])
        for invalid in [sender["id"],side,peer["id"]+"; kill-server"]:
            ask("session_send",to=invalid,message="no",fail=True)
        ask("session_send",to=peer["id"],message=" ",fail=True)
        ask("session_send",to=peer["id"],message="a"*4097,fail=True)
        msg=ask("session_send",to=peer["id"],message="Which API?\r\n\x1b[201~$(touch nope)",request_reply=True)
        assert msg["status"]=="queued" and msg["from"]==sender
        assert ask("session_inbox")["messages"]==[]
        assert ask("session_inbox",wait_for=msg["id"],timeout_seconds=1)["messages"]==[]
        assert not received.exists()
        tm("send-keys","-t",claude,"?")
        time.sleep(3.3)
        assert not received.exists() and "waiting for approval" in tm("capture-pane","-pt",claude)
        tm("send-keys","-t",claude,"!")
        wait(lambda:received.exists() and received.read_bytes().endswith(b"\x1b[201~\r"),True)
        wire=received.read_bytes()
        assert wire.startswith(b"\x1b[200~Message from AIMux session ") and wire.count(b"\x1b[201~")==wire.count(b"\r")==1,wire
        assert b"> Which API?\n> $(touch nope)" in wire and msg["id"].encode() in wire
        assert not (project/"nope").exists()
        check_focus("mail:aimux")
        wait(lambda:answer("session_inbox")["messages"][0]["status"],"submitted")
        answer("session_send",to=sender["id"],reply_to=msg["id"],request_reply=True,message="loop",fail=True)
        reply=answer("session_send",to=sender["id"],reply_to=msg["id"],message="Use v2")
        answer("session_send",to=sender["id"],reply_to=msg["id"],message="duplicate",fail=True)
        ask("session_send",to=peer["id"],reply_to=reply["id"],message="loop",fail=True)
        # A reply can trigger a turn even while the project is parked.
        tm("send-keys","-t",side,"C-c")
        wait(lambda:field("session_name",codex),"_aimux")
        tm("send-keys","-t",codex,"!")
        wait(lambda:received.read_bytes().count(b"\x1b[201~\r"),2)
        assert b"Answer from AIMux session " in received.read_bytes() and b"> Use v2" in received.read_bytes()
        wait(lambda:ask("session_inbox",wait_for=msg["id"])["messages"][0]["status"],"submitted")
        # Reading through MCP first claims the message without another paste.
        tm("send-keys","-t",claude,"?")
        # Simultaneous writes from independent clients must both survive,
        # including when encoded messages exceed the tmux command size limit.
        with ThreadPoolExecutor(2) as pool:
            sent=pool.submit(ask,"session_send",to=peer["id"],message="<"*4096,request_reply=True)
            note=answer("session_send",to=sender["id"],message="b"*4096)
            question=sent.result()
            incoming=answer("session_inbox")["messages"]
            assert incoming[-1]["status"]=="read" and incoming[-1]["id"]==question["id"]
            waiting=pool.submit(ask,"session_inbox",wait_for=question["id"],timeout_seconds=5)
            time.sleep(.3)
            ack=answer("session_send",to=sender["id"],message="Okay",reply_to=question["id"])
            got,=waiting.result()["messages"]
            assert got["status"]=="read" and got["id"]==ack["id"]
            assert note["id"] in [m["id"] for m in ask("session_inbox")["messages"]]
        tm("send-keys","-t",claude,"!")
        time.sleep(3.5)
        assert received.read_bytes().count(b"\x1b[201~\r")==2
        tm("kill-pane","-t",claude)
        assert ask("session_list")["sessions"]==[]
        answer("session_inbox",fail=True)
        ask("session_send",to=peer["id"],message="stale",fail=True)
        print("PASS MCP peer discovery, guarded question and reply, parked delivery, read suppression and stale endpoints")
    finally:
        for proc in procs:
            proc.stdin.close()
            proc.wait(timeout=3)
        tm("kill-server")
        received.unlink(missing_ok=True)

def pickers():
    # The native trees run in a client. Give each project distinct counts so
    # the test detects accidental expansion in the calling session's context.
    import re, termios
    tm("new-session","-d","-s","desk","-n","editor")
    client=None
    try:
        tm("set","-t","desk","@aimux_icons","ascii")
        tm("set","-t","desk","@aimux_counts","4:0:1")
        tm("new-session","-d","-s","review","-n","shell")
        tm("new-window","-d","-t","review:","-n","aimux")
        tm("set","-wt","review:aimux","@aimux_sidebar",field("pane_id","review:aimux"))
        tm("set","-t","review","@aimux_counts","12:2:3")
        tm("new-session","-d","-s","parked","-n","console")
        tm("set","-t","parked","@aimux_counts","0:1:0")
        tm("new-session","-d","-s","idle","-n","notes")
        tm("set","-t","idle","@aimux_counts","0:0:0")
        tm("new-session","-d","-s","_aimux")
        tm("set","-t","_aimux","@aimux_pool","1")
        master,slave=pty.openpty()
        if hasattr(termios,"tcsetwinsize"):
            termios.tcsetwinsize(slave,(38,120))
        client=subprocess.Popen(cmd+["attach","-t","desk"],stdin=slave,stdout=slave,stderr=slave,env=env)
        os.close(slave)
        data=bytearray()
        threading.Thread(target=drain,args=(master,data),daemon=True).start()
        wait(lambda:bool(tm("list-clients")),True)
        pane=field("pane_id","desk:editor")
        badges="\uf110 12  \uf059 2  ● 3"
        tm("set","-t","review","@aimux_icons","nerd")
        for conf,keys in (("portable.tmux.conf",["C-b","A"]),("aimux.tmux.conf",["C-b"])):
            tm("source-file",str(root/conf))
            for mode in ("s","w"):
                data.clear()
                press(*keys,mode)
                wait(lambda:field("pane_in_mode",pane),"1")
                wait(lambda:b"idle" in data,True)
                raw=data.decode(errors="replace")
                lines=re.sub(r"\x1b(?:\[[0-9;?]*[a-zA-Z]|\(B)","",raw).splitlines()
                tree="\n".join(lines[:9])
                assert "desk: 1 windows (attached)  ~ 4  * 1" in tree,tree
                assert "review: 2 windows  "+badges in tree,tree
                assert "parked: 1 windows  ? 1" in tree and "_aimux" not in tree,tree
                assert any(row.endswith("idle: 1 windows") for row in lines),tree
                assert tree.count(badges)==1+(mode=="w"),tree
                assert all(code in raw for code in ("\x1b[36m\uf110 12","\x1b[31m\uf059 2","\x1b[32m● 3")),repr(raw[:1200])
                if mode=="w":
                    assert any("aimux" in row and row.endswith(badges) for row in lines),tree
                    assert tree.count("? 1")==1 and tree.count("~ 4")==1,tree
                press("q")
                wait(lambda:field("pane_in_mode",pane),"0")
        print("PASS session and window pickers show scoped, coloured agent counts for both key tables")
    finally:
        tm("kill-server")
        if client:
            client.wait(timeout=3)
            os.close(master)

if len(sys.argv)==1 or "--pickers-only" in sys.argv:
    pickers()
if "--pickers-only" in sys.argv:
    tmp.cleanup()
    sys.exit(0)

if "--standalone-only" not in sys.argv and "--startup-only" not in sys.argv:
    messaging()
if "--messages-only" in sys.argv:
    tmp.cleanup()
    sys.exit(0)

if "--startup-only" not in sys.argv:
    standalone()
if "--standalone-only" in sys.argv:
    tmp.cleanup()
    sys.exit(0)

client = None
tm("new-session","-d","-s","one","-n","nvim","-c",str(project),"/bin/sh","-i")
try:
    # No dotfiles, bindings or patched font. Restrict discovery to our fixtures.
    bare = base/"bare"
    bare.mkdir()
    (bare/"tmux").symlink_to(shutil.which("tmux"))
    cfg = bare/"aimux/config.toml"
    cfg.parent.mkdir()
    def fresh():
        tm("new-session","-d","-s","stock","-n","shell","-c",str(project),"/bin/sh","-i")
        origin=field("pane_id","stock:shell")
        stock_env=dict(env,TMUX=str(base/"test.sock")+","+field("pid",origin)+",0",TMUX_PANE=origin,
                       XDG_CONFIG_HOME=str(bare),PATH=str(bare))
        subprocess.run([binary,"open"],cwd=project,env=stock_env,check=True)
        wait(lambda:field("@aimux_sidebar","stock:aimux").startswith("%"),True)
        return field("@aimux_sidebar","stock:aimux")
    def stock_view():
        return tm("capture-pane","-pt",panel)
    panel=fresh()
    wait(lambda:"No agent CLI found" in stock_view(),True)
    assert field("prefix","stock:")=="C-b"
    assert "Ctrl+a" not in stock_view() and "Ctrl+b" in stock_view(),stock_view()
    tm("kill-session","-t","stock")
    (bare/"codex").symlink_to(base/"codex")
    panel=fresh()
    wait(lambda:"d Codex" in stock_view(),True)
    lines=stock_view().splitlines()
    assert lines[0].strip()=="⣎⣱ ⢹⠁ ⡷⢾ ⡇⢸ ⢣⡜" and lines[1].strip()=="⠇⠸ ⠼⠄ ⠇⠸ ⠣⠜ ⠎⠱",lines
    assert lines[3].strip()==project.name and "q quit" in lines[-1],lines
    assert not preview("stock:aimux") and "c Claude" not in stock_view()
    tm("send-keys","-t",panel,"d")
    wait(lambda:"codex-1" in stock_view(),True)
    assert "⣎⣱" not in stock_view()
    assert not any(0xe000<=ord(c)<=0xf8ff for c in stock_view())
    tm("set","-wt",panel,"window-style","bg=#e4e2de")
    tm("send-keys","-t",panel,"Enter")
    wait(lambda:field("pane_id","stock:aimux"),preview("stock:aimux"))
    def selection_row():
        return next(line for line in tm("capture-pane","-pet",panel).splitlines() if "codex-1" in line)
    wait(lambda:"48;5;251" in selection_row(),True)
    tm("set","-wt",panel,"window-style","bg=#202020")
    wait(lambda:"48;5;238" in selection_row(),True)
    tm("select-pane","-t",panel)
    wait(lambda:"48;5;238" in selection_row(),False)
    print("PASS unfocused sidebar uses a muted full-width selection on light and dark panes")
    tm("kill-session","-t","stock")
    cfg.write_text('[general]\ndefault_provider="codex"\nsidebar_width=34\nicons="ascii"\n')
    panel=fresh()
    wait(lambda:"codex-1" in stock_view(),True)
    assert field("pane-border-lines",panel)=="simple"
    assert field("pane_width",panel)=="34" and stock_view().isascii(),stock_view()
    diag=subprocess.run([binary,"doctor"],env=dict(env,TMUX=str(base/"test.sock")+","+field("pid",panel)+",0",
                        XDG_CONFIG_HOME=str(bare),PATH=str(bare)),capture_output=True,text=True)
    assert diag.returncode==0 and "tmux commands checked" in diag.stdout,diag
    tm("kill-session","-t","stock")
    cfg.write_text("""[general]
default_provider="demo"
[providers.demo]
executable="codex"
args=["a b", "$HOME", ";", "literal;"]
""")
    panel=fresh()
    wait(lambda:"demo-1" in stock_view(),True)
    custom=preview("stock:aimux")
    wait(lambda:"flags a b $HOME ; literal;" in tm("capture-pane","-pt",custom),True)
    tm("kill-session","-t","stock")
    print("PASS stock prefix, no CLI, Codex-only startup, ASCII width, doctor and literal custom argv",flush=True)
    if "--startup-only" in sys.argv:
        sys.exit(0)

    original=tm("list-keys","-T","prefix","c")
    tm("source-file",str(root/"portable.tmux.conf"))
    assert tm("show","-gqv","@aimux-bound")=="A"
    tm("set","-g","@aimux-key","F12")
    tm("source-file",str(root/"portable.tmux.conf"))
    assert tm("show","-gqv","@aimux-bound")=="F12"
    assert "switch-client -T aimux" in tm("list-keys","-T","prefix","F12")
    assert "aimux_pool" in tm("list-keys","-T","aimux","s")
    tm("set","-g","@aimux-key","off")
    tm("source-file",str(root/"portable.tmux.conf"))
    assert tm("show","-gqv","@aimux-bound")==""
    tm("set","-g","@aimux-key","c")
    tm("source-file",str(root/"portable.tmux.conf"))
    assert original==tm("list-keys","-T","prefix","c")
    print("PASS optional bindings preserve other prefix keys and support disabling",flush=True)
    tm("set-environment","-t","one","AIMUX_TEST_PROJECT","one")
    tm("set","-g","prefix","C-a",";","bind","m","resize-pane","-Z",";","bind","-n","C-Left","select-pane","-L",";","bind","-n","C-Right","select-pane","-R")
    tm("source-file",str(root/"aimux.tmux.conf"))
    cfg.unlink()
    tm("set","-gu","@aimux_legacy_appearance")
    panel=fresh()
    wait(lambda:"d Codex" in stock_view(),True)
    tm("send-keys","-t",panel,"d")
    wait(lambda:"\uf121" in stock_view(),True)
    tm("kill-session","-t","stock")
    tm("set","-g","@aimux_legacy_appearance","1")
    cfg.write_text('[general]\ndefault_provider="codex"\nicons="ascii"\n')
    panel=fresh()
    wait(lambda:"codex-1" in stock_view(),True)
    assert stock_view().isascii(),stock_view()
    tm("kill-session","-t","stock")
    print("PASS original tmuxinator bindings restore provider icons and respect explicit config",flush=True)
    master,slave = pty.openpty()
    client = subprocess.Popen(cmd+["attach","-t","one"],stdin=slave,stdout=slave,stderr=slave,env=env)
    threading.Thread(target=drain,args=(master,stream),daemon=True).start()
    time.sleep(.2)
    tm("set","-g","base-index","1",";","setw","-g","pane-base-index","1")
    tm("new-window","-d","-n","claude","-t","one:","/bin/sh","-i")
    press("C-a","c")
    wait(lambda:field("window_name","one:"),"claude")
    tm("split-window","-t","one:claude","/bin/sh","-i")
    press("C-a","[")
    wait(lambda:field("window_zoomed_flag","one:claude"),"1")
    wait(lambda:field("pane_index","one:claude"),"1")
    print("PASS existing Claude bindings")
    tm("select-window","-t","one:nvim")
    open_window()
    wait(lambda: field("window_name","one:"),"aimux")
    wait(active,"claude")
    wait(lambda: "running one claude" in tm("capture-pane","-p","-t",preview()), True)
    side = field("@aimux_sidebar")
    wait(lambda: "\uf069" in tm("capture-pane","-p","-t",side), True)
    assert "%" not in tm("capture-pane","-p","-t",side)
    assert tm("list-sessions","-F","#{session_name}")=="one"
    print("PASS Claude auto-start, no pool needed for one agent")
    # Reproduce layout changes as a detached tmuxinator session attaches.
    tm("resize-pane","-t",side,"-x","47",";","resize-pane","-t",side,"-x","28")
    def clean_sidebar():
        rows=tm("capture-pane","-p","-t",side).splitlines()
        return (rows[0].strip()==project.name and rows[1].strip()=="─"*26
                and sum("claude-1" in row for row in rows)==1 and "q quit" in rows[-1]
                and sum("q quit" in row for row in rows)==1)
    wait(clean_sidebar,True)
    def project_highlighted():
        import re
        title=tm("capture-pane","-pe","-t",side).splitlines()[0]
        return bool(re.search(r"\x1b\[(?:\d+;)*7(?:;|m)", title))
    wait(project_highlighted,True)
    print("PASS startup resize preserves a single highlighted agent and footer")
    check_focus()
    first=preview()
    wait(lambda:field("@aimux_active"),"claude-1")
    assert str(project) in tm("capture-pane","-pJ","-t",first).replace("\n","")
    assert field("pane_id")==side
    press("C-c")
    wait(lambda: "aimux" not in tm("list-windows","-t","one","-F","#{window_name}").splitlines(),True)
    wait(lambda: field("session_name",first),"_aimux")
    press("C-a","c")
    wait(lambda:field("window_name","one:"),"aimux")
    wait(preview,first)
    side=field("@aimux_sidebar")
    check_focus()
    assert tm("list-windows","-t","one","-F","#{window_name}").splitlines()[1]=="aimux"
    print("PASS one-agent exit and return to the second window")
    launch("d","codex")
    assert "flags --no-daemon -c mcp_servers.aimux.command" in tm("capture-pane","-pJ","-t",preview())
    launch("o","opencode")
    launch("a","agy")
    interactive=dict(line.split() for line in tm("list-panes","-a","-f","#{==:#{@aimux_owner},"+field("session_id",side)+"}","-F","#{@aimux_provider} #{pane_id}").splitlines())
    wait(lambda: tm("capture-pane","-p","-t",side).count("\uf110 ")==4,True)
    sidebar=tm("capture-pane","-p","-t",side)
    assert sidebar.splitlines()[0].strip()==project.name
    assert "Working" not in sidebar
    for i,icon in enumerate(("\uf069","\uf121","\uf120","\uf135")):
        assert sidebar.splitlines()[2+i].strip()==icon+" \uf110 "+("claude","codex","opencode","agy")[i]+"-1"
    tm("send-keys","-t",side,"Up")
    time.sleep(.25)
    assert field("pane_id")==side
    assert "opencode" in tm("list-panes","-t","one:aimux","-F","#{@aimux_provider}")
    tm("send-keys","-t",side,"Up")
    time.sleep(.25)
    assert "codex" in tm("list-panes","-t","one:aimux","-F","#{@aimux_provider}")
    tm("send-keys","-t",side,"Escape")
    time.sleep(.15)
    assert "agy" in tm("list-panes","-t","one:aimux","-F","#{@aimux_provider}")
    print("PASS status, session names, live preview, Escape")
    press("C-Right")
    assert active()=="agy"
    wait(project_highlighted,False)
    press("C-a","]")
    wait(active,"claude")
    assert field("pane_id")==first and field("window_zoomed_flag")=="0"
    press("C-a","m")
    wait(lambda:field("window_zoomed_flag"),"1")
    for key,name in [("[","agy"),("]","claude"),("]","codex"),("Enter","claude")]:
        press("C-a",key)
        wait(active,name)
        assert field("window_zoomed_flag")=="1", key
    print("PASS launch, Ctrl+arrows, cycle, wrap, last, zoom")
    tm("select-window","-t","one:nvim")
    press("C-a","c")
    wait(lambda:field("pane_id"),side)
    assert field("window_zoomed_flag")=="0"
    print("PASS prefix+c reopens zoomed AI on sidebar")
    press("r")
    tm("send-keys","-t",side,"billing","Enter")
    wait(lambda:field("@aimux_label",first),"billing")
    tm("select-window","-t","one:nvim")
    press("C-a","c")
    wait(lambda:field("window_name","one:"),"aimux")
    tm("select-window","-t","one:nvim")
    open_window()
    wait(lambda:field("window_name","one:"),"aimux")
    assert field("pane_id",first)==first
    assert len(tm("list-panes","-a","-f","#{@aimux_provider}").splitlines())==4
    print("PASS unzoom, rename, prefix+c and reopen without duplicates")
    old_pid=field("pane_pid",side)
    tm("select-window","-t","one:nvim")
    tm("send-keys","-t","one:nvim","aimux reload","Enter")
    wait(lambda:field("pane_pid",side)!=old_pid,True)
    wait(lambda:"billing" in tm("capture-pane","-p","-t",side),True)
    assert field("window_id",first)==field("window_id",side)
    print("PASS reload preserves running agents")
    assert field("@aimux_pool","_aimux:")=="1"
    for key in ("s","w"):
        stream.clear()
        press("C-a",key)
        # The expanded tree can insert color escapes between the name and colon.
        wait(lambda:b"one" in stream and b"(attached)" in stream,True)
        assert b"_aimux" not in stream
        if key=="w":
            assert b"nvim" in stream
        press("q")
    print("PASS session and window pickers hide the parking session")
    tm("new-session","-d","-s","two","-e","AIMUX_TEST_PROJECT=two","-n","aimux","-c",str(base),binary,"sidebar")
    wait(lambda:tm("list-panes","-t","two:aimux","-f","#{@aimux_provider}","-F","#{@aimux_provider}"),"claude")
    wait(lambda: "running two claude" in tm("capture-pane","-p","-t",preview("two:aimux")),True)
    side2=field("@aimux_sidebar","two:aimux")
    for key,name in [("o","opencode"),("d","codex")]:
        tm("send-keys","-t",side2,key)
        wait(lambda:tm("list-panes","-t","two:aimux","-f","#{@aimux_provider}","-F","#{@aimux_provider}"),name)
        check_focus("two:aimux")
        wait(lambda: "running two "+name in tm("capture-pane","-p","-t",preview("two:aimux")), True)
    tm("send-keys","-t",side2,"F6")
    wait(lambda:tm("list-panes","-t","two:aimux","-f","#{@aimux_provider}","-F","#{@aimux_provider}"),"opencode")
    assert field("@aimux_label",first)=="billing"
    assert field("window_id",first)==field("window_id",side)
    print("PASS project isolation")
    press("u")
    press("c")
    wait(lambda:"Resume billing task" in tm("capture-pane","-p","-t",side),True)
    tm("send-keys","-t",side,"Enter")
    wait(lambda:"flags --resume test-345" in tm("capture-pane","-p","-t",preview()),True)
    resumed=preview()
    check_focus()
    def sidebar_has(text):
        return text in tm("capture-pane","-p","-t",side)
    def sidekey(key):
        tm("send-keys","-t",side,key)
        time.sleep(.23 if len(key)==1 or key=="Space" else .13)
    def shown(text):
        return text.encode() in stream
    def modal(key):
        os.write(master,{"CtrlD":b"\x04","CtrlW":b"\x17","AltEnter":b"\x1b\r","Left":b"\x1b[D","Right":b"\x1b[C","Up":b"\x1b[A","Down":b"\x1b[B","Enter":b"\r","Escape":b"\x1b","Tab":b"\t","Space":b" "}.get(key,key.encode()))
        time.sleep(.23)
    # Simulate tmux's dark default popup against a light active pane.
    def test_style():
        tm("set","-w","-t",side,"window-active-style","fg=default,bg=colour230",
           ";","set","-w","-t",side,"popup-style","fg=white,bg=colour233",
           ";","set","-w","-t",side,"popup-border-style","fg=white,bg=colour232")
        time.sleep(.1)
    test_style()
    def popup(key):
        stream.clear()
        sidekey(key)
        try:
            wait(lambda:shown({"n":"New agent","f":"Fork conversation","?":"Reading details","h":"Hand off","m":"Merge changes","w":"Worktrees"}[key]) or (key=="?" and shown("Worktree")),True)
        except AssertionError:
            print(tm("capture-pane","-p","-t",side),bytes(stream[-600:]))
            raise
        assert field("pane_id")==side
        assert field("window_panes")=="1" or field("window_zoomed_flag")=="1"
        wait(lambda:sidebar_has("╭─ ") and sidebar_has("╯"),True)
        assert b"48;5;230" in stream and b"48;5;233" not in stream and b"48;5;232" not in stream,bytes(stream[:280])
    (base/".codex").mkdir(exist_ok=True)
    (base/".codex/models_cache.json").write_text(json.dumps({"models":[dict(slug="smoke-codex",visibility="list",supported_reasoning_levels=[dict(effort="high")])]}))
    transcript_dir=base/".claude/projects/demo"
    transcript_dir.mkdir(parents=True)
    (transcript_dir/"test-345.jsonl").write_text(json.dumps(dict(sessionId="test-345",type="user",message=dict(role="user",content="Actual message from saved conversation")))+"\n")
    popup("f")
    modal("Down")
    modal("Right")
    wait(lambda:shown("smoke-codex"),True)
    modal("Down")
    modal("Right")
    wait(lambda:shown("Effort"),True)
    modal("Down")
    modal("Enter")
    wait(lambda:shown("Actual message from saved conversation"),True)
    assert shown("Recent messages")
    modal("Escape")
    print("PASS saved messages take precedence over terminal content")
    popup("f")
    wait(lambda:shown("New Git worktree"),True)
    modal("Enter")
    wait(lambda:preview()!=resumed and bool(preview()),True)
    child=preview()
    check_focus()
    wait(lambda:"--fork-session" in tm("capture-pane","-pJ","-t",child),True)
    child_dir=pathlib.Path(field("pane_current_path",child))
    assert child_dir.parent.resolve()==(base/"data/aimux/worktrees").resolve()
    assert (child_dir/"notes").read_text()=="changed" and (child_dir/"new file").read_text()=="extra"
    assert child_dir.name=="claude-default-1",child_dir
    assert git("branch","--list","aimux/*")
    wait(lambda:sidebar_has("\uf126 claude-default-1") and sidebar_has("claude-2"),True)
    check_focus()
    wait(lambda:sidebar_has("▾ fix-parser"),True)
    popup("?")
    wait(lambda:shown("aimux/claude-default-1"),True)
    assert shown("1 unstaged") and shown("1 untracked")
    modal("Tab")
    wait(lambda:shown("Stop all and exit") and shown("Park and exit"),True)
    modal("Down")  # Fork shortcuts follow the quit and park keys.
    modal("Down")
    wait(lambda:shown("Fork agent"),True)
    modal("?")
    wait(lambda:sidebar_has("▾ fix-parser"),True)
    print("PASS branch, dirty counts and shortcut details")
    sidekey("Space")
    wait(lambda:sidebar_has("▸ fix-parser"),True)
    sidekey("x")
    assert field("window_id",child)==field("window_id",side)
    sidekey("r")
    tm("send-keys","-t",side,"Billing","Enter")
    wait(lambda:sidebar_has("▸ Billing"),True)
    sidekey("Space")
    sidekey("Down")
    sidekey("Down")
    sidekey("r")
    tm("send-keys","-t",side,"Review","Enter")
    wait(lambda:field("@aimux_label",child),"Review")
    wait(lambda:sidebar_has("\uf126 Review"),True)
    (child_dir/"merge-me").write_text("isolated change")
    sidekey("x")
    wait(lambda:sidebar_has("Worktree has changes"),True)
    assert sidebar_has("aimux/"+child_dir.name) and preview()==child
    sidekey("Escape")
    wait(lambda:sidebar_has("q quit"),True)
    assert child_dir.is_dir() and preview()==child
    print("PASS native fork, inherited working tree, group collapse and rename")
    popup("f")
    modal("Space")
    wait(lambda:shown("Share current folder"),True)
    modal("d")
    wait(lambda:shown("Share with Codex?"),True)
    modal("Escape")
    assert field("pane_id")==side and field("window_id",child)==field("window_id",side)
    popup("f")
    modal("Space")
    modal("d")
    wait(lambda:shown("Share with Codex?"),True)
    modal("Enter")
    wait(active,"codex")
    cross=preview()
    check_focus()
    assert not field("@aimux_model",cross), "cancelled selection persisted"
    wait(lambda:"End of excerpt" in tm("capture-pane","-pJ","-t",cross),True)
    assert pathlib.Path(field("pane_current_path",cross)).resolve()==child_dir.resolve()
    check_focus()
    sidekey("x")
    wait(lambda:field("window_id",child)==field("window_id",side),True)
    popup("h")
    modal("Right")
    wait(lambda:shown("smoke-codex"),True)
    modal("Left")
    modal("Up")
    modal("Up")
    modal("Up")
    modal("Right")
    wait(lambda:shown("vendor/sample"),True)
    modal("Down")
    modal("Right")
    wait(lambda:shown("Effort"),True)
    modal("Down")
    modal("Enter")
    wait(lambda:shown("Share with OpenCode?"),True)
    assert shown("Current checkout") and shown("Visible prompt only")
    modal("Check the parser")
    modal("AltEnter")
    assert field("pane_id")==side
    modal("Report the tests")
    modal("Tab")
    modal("Tab")
    modal("Enter")
    wait(active,"opencode")
    handed=preview()
    check_focus()
    assert field("@aimux_model",handed)=="vendor/sample"
    assert field("@aimux_effort",handed)=="high"
    wait(lambda:"Check the parser\nReport the tests" in tm("capture-pane","-pJ","-t",handed),True)
    wait(lambda:"mini --model vendor/sample#high" in tm("capture-pane","-pJ","-t",handed),True)
    assert pathlib.Path(field("pane_current_path",handed)).resolve()==child_dir.resolve()
    wait(lambda:"handoff of a coding" in tm("capture-pane","-pJ","-t",handed),True)
    check_focus()
    sidekey("x")
    wait(lambda:field("window_id",child)==field("window_id",side),True)
    print("PASS reviewed handoff keeps original and shares selected worktree")
    tm("send-keys","-t",child,"empty-screen","Enter")
    wait(lambda:tm("capture-pane","-p","-t",child),"Ready")
    popup("f")
    modal("Space")
    modal("d")
    wait(lambda:shown("Enter start without context"),True)
    modal("Enter")
    wait(active,"codex")
    blank=preview()
    check_focus()
    wait(lambda:"running one codex" in tm("capture-pane","-pJ","-t",blank),True)
    assert "End of excerpt" not in tm("capture-pane","-pJ","-t",blank)
    assert pathlib.Path(field("pane_current_path",blank)).resolve()==child_dir.resolve()
    check_focus()
    sidekey("x")
    wait(lambda:field("window_id",child)==field("window_id",side),True)
    print("PASS Enter launches Codex without context from an empty preview")
    popup("m")
    assert shown("1 of 1 files selected") and shown("merge-me")
    modal("Space")
    modal("Space")
    modal("d")
    wait(lambda:shown("isolated change"),True)
    modal("Escape")
    modal("Enter")
    wait(lambda:shown("Apply selected changes"),True)
    assert not (project/"merge-me").exists()
    modal("y")
    wait(lambda:shown("Applied to parent"),True)
    assert (project/"merge-me").read_text()=="isolated change"
    assert git("diff","--cached","--name-only")==""
    modal("x")
    wait(lambda:shown("Close panes"),True)
    modal("q")
    sidekey("x")
    wait(lambda:field("window_id",resumed)==field("window_id",side),True)
    wait(child_dir.exists,False)
    wait(lambda:sidebar_has("Billing") and not sidebar_has("▾ Billing"),True)
    popup("w")
    wait(lambda:shown("Archived") and shown("KiB") and shown("archived 1"),True)
    modal("u")
    modal("y")
    wait(lambda:shown("Worktree restored"),True)
    assert (child_dir/"merge-me").read_text()=="isolated change"
    modal("q")
    (child_dir/"merge-me").write_text("follow-up change")
    popup("w")
    modal("m")
    wait(lambda:shown("1 of 1 files selected"),True)
    modal("Enter")
    modal("y")
    wait(lambda:shown("Archived"),True)
    assert (project/"merge-me").read_text()=="follow-up change"
    wait(child_dir.exists,False)
    modal("q")
    print("PASS reviewed merge, active protection, singleton row, cleanup and restore")
    print("PASS portable fork review, cancel, shared source dir and worktree retention")
    press("x")
    wait(lambda:resumed not in tm("list-panes","-a","-F","#{pane_id}").splitlines(),True)
    wait(lambda:field("pane_id"),side)
    assert field("window_id",first)==field("window_id",side)
    print("PASS resume by ID, x kills only selected agent")
    press("C-c")
    wait(lambda: "aimux" not in tm("list-windows","-t","one","-F","#{window_name}").splitlines(),True)
    assert field("session_name",first)=="_aimux"
    press("C-a","c")
    wait(lambda:field("window_name","one:"),"aimux")
    wait(preview,first)
    side=field("@aimux_sidebar")
    check_focus()
    press("Enter")
    wait(lambda:field("pane_id"),first)
    test_style()
    print("PASS Ctrl+C parks, prefix+c reopens same agent")
    
    server,call=connect(first)
    second,other=connect(field("pane_id","two:aimux"))
    foreign=other("session_list")["self"]["id"]
    assert foreign not in [p["id"] for p in call("session_list")["sessions"]]
    call("session_send",to=foreign,message="other project",fail=True)
    call("spawn",fail=True,provider="sh",task="hello")
    for provider in ("codex","opencode","agy","claude"):
        options=dict(label="OAuth review") if provider=="codex" else {}
        job=call("spawn",provider=provider,task="inspect $(touch nope) with spaces",**options)
        jid=job["id"]
        assert job.get("label")==options.get("label")
        assert job["branch"].startswith("aimux/"+provider+"-default-"),job
        assert field("pane_id")==first
        assert call("wait",id=jid)["status"]=="completed"
        assert call("status",id=jid)["status"]=="completed"
        output=call("result",id=jid)["result"]
        assert "one: delegated by "+provider in output and "$(touch nope)" in output,output
        assert pathlib.Path(job["directory"]).resolve()!=project.resolve()
        assert not (pathlib.Path(job["directory"])/"nope").exists()
        if provider=="codex":
            wait(lambda:sidebar_has("OAuth review"),True)
            assert "OAuth review" not in output and not sidebar_has(job["branch"].split("/")[-1])
            wait(lambda:field("@aimux_pending","one:"),"1")
            event=field("@aimux_job_event",jid)
            assert event
            task_file=pathlib.Path(job["directory"])/"from-worker"
            task_file.write_text("reviewable")
            assert "reviewable" in call("diff",id=jid)["result"]
            other("diff",id=jid,fail=True)
            other("revise",id=jid,task="test",fail=True)
            other("request_merge",id=jid,fail=True)
            assert call("revise",id=jid,task="review this again")["status"]=="running"
            assert call("wait",id=jid)["status"]=="completed"
            assert field("@aimux_job_event",jid)!=event
            revised=call("result",id=jid)
            assert "review this again" in revised["result"] and revised["label"]=="OAuth review"
            assert revised["branch"]==job["branch"] and revised["directory"]==job["directory"]
            assert "Review requested" in call("request_merge",id=jid)["result"]
            assert not (project/"from-worker").exists()
            press("C-Left")
            popup("w")
            wait(lambda:shown("Review requested"),True)
            modal("q")
            press("C-Right")
            wait(lambda:field("pane_id"),first)
            press("C-Left")
            sidekey("Down")
            wait(preview,jid)
            stream.clear()
            sidekey("b")
            wait(lambda:shown("Choose an agent"),True)
            modal("Enter")
            wait(lambda:shown("Outgoing message"),True)
            assert shown("Send to claude-1")
            assert call("revise",id=jid,task="replacement")["status"]=="running"
            assert call("wait",id=jid)["status"]=="completed"
            modal("Enter")
            wait(lambda:shown("Result changed"),True)
            modal("Escape")
            modal("Escape")
            sidekey("Escape")
            wait(preview,first)
            press("C-Right")
            wait(lambda:field("pane_id"),first)
            print("PASS MCP review, revision, proposal, stale send guard and caller isolation")
        if provider=="claude":
            call("revise",id=jid,task="auth-test")
            assert call("wait",id=jid)["status"]=="failed"
            assert call("result",id=jid)["result"]=="HTTP 401 Invalid API key"
            original_config=config.read_text()
            config.write_text(original_config.replace("claude_use_api_key = false","claude_use_api_key = true"))
            try:
                call("revise",id=jid,task="billing-opt-in")
                assert call("wait",id=jid)["status"]=="completed"
            finally:
                config.write_text(original_config)
            print("PASS Claude default key removal, API key opt-in and structured error reporting")
        if provider=="agy":
            assert "plan unverified" not in tm("capture-pane","-pJ","-S","-","-t",jid)
            call("revise",id=jid,task="agy-events")
            wait(lambda:"Run git" in base64.urlsafe_b64decode(field("@aimux_progress",jid)+"===").decode(),True)
            updates=[]
            start=time.monotonic()
            assert call("wait",id=jid,timeout_seconds=30,updates=updates)["status"]=="completed"
            assert time.monotonic()-start<10
            assert any("Run git" in msg for msg in updates) and "completed" in updates[-1],updates
            assert all("private" not in msg and "git status" not in msg for msg in updates),updates
            assert call("result",id=jid)["result"]==review
            assert base64.urlsafe_b64decode(field("@aimux_result",jid)+"===").decode()==review
            print("PASS agy step updates and long multiline result in tmux and MCP")
        assert other("list")["jobs"]==[]
        other("result",id=jid,fail=True)
        assert call("list")["jobs"][0]["id"]==jid
        if provider=="opencode":
            press("C-Left")
            sidekey("Down")
            wait(preview,jid)
            sidekey("x")
            wait(preview,first)
            wait(pathlib.Path(job["directory"]).exists,False)
            wait(lambda:git("branch","--list",job["branch"]),"")
            press("C-Right")
            wait(lambda:field("pane_id"),first)
            print("PASS sidebar x removes only the unchanged single MCP checkout and branch")
        elif provider=="codex":
            # Navigate in the same tmux command, before the sidebar can poll.
            press("C-Left")
            wait(lambda:field("pane_id"),side)
            tm("kill-pane","-t",jid,";","send-keys","-t",side,"Down")
            wait(preview,interactive["codex"])
            assert not sidebar_has("can't find")
            sidekey("Escape")
            wait(preview,first)
            press("C-Right")
            wait(lambda:field("pane_id"),first)
            print("PASS sidebar navigation skips a worker that just exited")
        else:
            tm("kill-pane","-t",jid)
    for who in ("codex","opencode","agy"):
        caller,invoke=connect(interactive[who])
        job=invoke("spawn",provider="claude",task="from "+who)
        assert invoke("wait",id=job["id"])["status"]=="completed"
        assert "from "+who in invoke("result",id=job["id"])["result"]
        assert call("list")["jobs"]==[] and other("list")["jobs"]==[]
        tm("kill-pane","-t",job["id"])
        caller.stdin.close()
        caller.wait(timeout=3)
    print("PASS all four interactive callers receive AIMux delegation guidance and can delegate independently")
    job=call("spawn",provider="codex",task="slow")
    jid=job["id"]
    other("cancel",id=jid,fail=True)
    worker_id="codex:"+jid+":"+field("pane_pid",jid)
    assert worker_id not in [p["id"] for p in call("session_list")["sessions"]]
    call("session_send",to=worker_id,message="worker",fail=True)
    call("cancel",id=first,fail=True)
    wait(lambda:"Working" in tm("capture-pane","-p","-t",jid),True)
    pidfile=pathlib.Path(job["directory"])/".worker-pid"
    wait(pidfile.exists,True)
    worker_pid=int(pidfile.read_text())
    call("wait",id=jid,timeout_seconds=301,fail=True)
    assert call("wait",id=jid,timeout_seconds=1)["status"]=="running"
    recursive=subprocess.run([binary,"mcp"],input="",text=True,capture_output=True,timeout=3,
                             env=dict(env,TMUX=str(base/"test.sock")+","+field("pid")+",0",TMUX_PANE=jid))
    assert recursive.returncode!=0 and "interactive AIMux pane" in recursive.stderr
    assert call("cancel",id=jid)["status"]=="cancelled"
    def worker_stopped():
        try:
            os.kill(worker_pid,0)
            return False
        except ProcessLookupError:
            return True
    wait(worker_stopped,True)
    assert call("list")["jobs"]==[]
    specs=[dict(provider="codex",model="smoke-codex",effort="high",label="API review"),dict(provider="codex",label="Test gaps")]
    assert call("models",provider="agy")["models"][0]==dict(model="mock-high",name="Mock High",included_effort="high")
    assert call("models",provider="opencode")["models"]==[dict(model="vendor/sample",efforts=["high"])]
    assert "mock-high" in call("spawn",provider="agy",model="mock",task="test",fail=True)
    bad=call("swarm_spawn",mode="review",task="test",workers=[specs[0],dict(provider="agy",model="mock-high",effort="low")],fail=True)
    assert "workers[1]" in bad and "mock-high" in bad and "effort" in bad,bad
    assert not call("list")["jobs"]
    solo=call("spawn",provider="agy",model="retired-model",task="Retry one worker")
    assert call("wait",id=solo["id"])["status"]=="failed"
    call("dismiss",id=solo["id"],fail=True)
    call("result",id=solo["id"])
    assert call("retry",id=solo["id"])["model"]=="retired-model"
    assert call("wait",id=solo["id"])["status"]=="failed"
    call("dismiss",id=solo["id"],fail=True)
    call("retry",id=solo["id"],model="",effort="")
    assert call("wait",id=solo["id"])["status"]=="completed"
    reply=call("result",id=solo["id"])["result"]
    assert "Retry one worker" in reply and "--model" not in reply,reply
    other("dismiss",id=solo["id"],fail=True)
    assert call("dismiss",id=solo["id"])["dismissed"]==[solo["id"]]
    assert not pathlib.Path(solo["directory"]).exists()
    changed=call("spawn",provider="codex",task="Check edits")
    assert call("wait",id=changed["id"])["status"]=="completed"
    call("result",id=changed["id"])
    changed_file=pathlib.Path(changed["directory"])/"keep-this"
    changed_file.write_text("preserve")
    assert call("dismiss",id=changed["id"])["kept_worktrees"]==[changed["directory"]]
    assert changed_file.read_text()=="preserve"
    call("swarm_spawn",mode="divide",task="test",workers=specs,fail=True)
    call("swarm_spawn",mode="review",task="test",workers=specs[:1],fail=True)
    plan=call("spawn",provider="agy",task="Review the plan",label="Plan review")
    sw=call("swarm_spawn",mode="review",label="Parser review extra",task="Check parser",workers=specs)
    sid=sw["id"]
    assert sw["label"]=="Parser review" and all(j["swarm_label"]==sw["label"] for j in sw["jobs"])
    assert len(sw["jobs"])==2 and field("pane_id")==first
    assert len({j["branch"] for j in sw["jobs"]})==2
    assert all((pathlib.Path(j["directory"])/"new file").read_text()=="extra" for j in sw["jobs"])
    other("swarm_cancel",id=sid,fail=True)
    other("swarm_results",id=sid,fail=True)
    assert len(call("swarm_status",id=sid)["jobs"])==2
    updates=[]
    assert all(j["status"]=="completed" for j in call("swarm_wait",id=sid,updates=updates)["jobs"])
    assert all(any(sw["label"] in msg and j["label"] in msg and "completed" in msg for msg in updates) for j in sw["jobs"]),updates
    print("PASS MCP progress, early completion, bounded waits and swarm labels")
    results=call("swarm_results",id=sid)["jobs"]
    assert {j["label"] for j in results}=={"API review","Test gaps"}
    wait(lambda:sidebar_has("Parser review") and sidebar_has("API review") and sidebar_has("Test gaps"),True)
    rows=tm("capture-pane","-p","-t",side).splitlines()
    parent=next(i for i,line in enumerate(rows) if "claude-1" in line)
    assert rows[parent].strip().startswith("\uf069"),rows
    assert rows[parent+1].startswith(" ├─ ") and "Plan review" in rows[parent+1],rows
    assert rows[parent+2].startswith(" └─ ▾ ⚡ ") and "Parser review" in rows[parent+2],rows
    assert rows[parent+3].startswith("    ├─ ") and rows[parent+4].startswith("    └─ "),rows
    assert call("wait",id=plan["id"])["status"]=="completed"
    call("result",id=plan["id"])
    call("dismiss",id=plan["id"])
    print("PASS delegated worker and swarm under the same parent, with nested swarm members")
    assert call("swarm_status",id=sid)["label"]=="Parser review"
    assert all("Independent review only" in j["result"] for j in results)
    assert any("--model smoke-codex" in j["result"] for j in results)
    call("swarm_spawn",mode="compete",task="too many",workers=specs*2,fail=True)
    other("swarm_add",id=sid,worker=specs[0],fail=True)
    call("swarm_add",id=sid,worker=dict(provider="agy",model="mock-high",effort="low"),fail=True)
    call("retry",id=results[0]["id"],fail=True)
    call("revise",id=results[0]["id"],task="Follow-up on just this member")
    assert call("wait",id=results[0]["id"])["status"]=="completed"
    events={j["id"]:field("@aimux_job_event",j["id"]) for j in results}
    (project/"new file").write_text("later parent edit")
    added=call("swarm_add",id=sid,worker=dict(provider="agy",model="retired-model",label="Model review"))
    (project/"new file").write_text("extra")
    jid=added["id"]
    assert added["swarm_id"]==sid and (pathlib.Path(added["directory"])/"new file").read_text()=="extra"
    assert added["swarm_label"]=="Parser review"
    assert call("wait",id=jid)["status"]=="failed"
    assert "Model unavailable" in call("result",id=jid)["result"]
    other("retry",id=jid,fail=True)
    call("retry",id=jid,model="bad id",fail=True)
    call("retry",id=jid,model="mock-high",effort="low",fail=True)
    assert call("status",id=jid)["model"]=="retired-model"
    retried=call("retry",id=jid,model="mock-high",effort="high")
    assert all(retried[key]==added[key] for key in ("id","directory","branch","label","swarm_id","swarm_label","mode"))
    assert call("wait",id=jid)["status"]=="completed"
    reply=call("result",id=jid)["result"]
    assert "--model mock-high" in reply and "--effort" not in reply and "Check parser" in reply and reply.count("Independent review only")==1,reply
    assert all(field("@aimux_job_event",p)==stamp for p,stamp in events.items())
    call("swarm_add",id=sid,worker=specs[0])
    call("swarm_add",id=sid,worker=specs[0],fail=True)
    members=call("swarm_wait",id=sid)["jobs"]
    assert len(members)==4 and all(j["status"]=="completed" for j in members)
    print("PASS MCP model discovery, validation, snapshot-safe swarm additions and in-place retries")
    call("swarm_dismiss",id=sid,fail=True)
    assert len(call("swarm_status",id=sid)["jobs"])==4
    call("swarm_results",id=sid)
    other("swarm_dismiss",id=sid,fail=True)
    dismissed=call("swarm_dismiss",id=sid)
    assert set(dismissed["dismissed"])=={j["id"] for j in members}
    # The sidebar can win the race to clean a closed swarm pane.
    for member in members:
        wait(pathlib.Path(member["directory"]).exists,False)
        wait(lambda:git("branch","--list",member["branch"]),"")
    assert not call("list")["jobs"]
    print("PASS caller-only dismissal after reading the latest results, unchanged cleanup and edit retention")
    sw=call("swarm_spawn",mode="compete",task="slow",workers=specs)
    assert sw["label"].startswith("swarm-")
    call("swarm_dismiss",id=sw["id"],fail=True)
    sibling=call("swarm_spawn",mode="review",label="Checkout",task="Check boundaries",workers=specs)
    assert sibling["id"]!=sw["id"] and sibling["label"]=="Checkout"
    assert {j["swarm_label"] for j in call("list")["jobs"]}=={sw["label"],"Checkout"}
    assert call("swarm_wait",id=sibling["id"])["label"]=="Checkout"
    wait(lambda:sidebar_has("Checkout"),True)
    rows=tm("capture-pane","-p","-t",side).splitlines()
    parent=next(i for i,line in enumerate(rows) if "claude-1" in line)
    assert rows[parent+1].startswith(" ├─ ▾ ⚡ "+sw["label"]),rows
    assert rows[parent+4].startswith(" └─ ▾ ⚡ Checkout"),rows
    call("swarm_cancel",id=sibling["id"])
    assert {j["swarm_id"] for j in call("list")["jobs"]}=={sw["id"]}
    print("PASS independent sibling swarms with separate group and worker labels")
    for j in sw["jobs"]:
        wait((pathlib.Path(j["directory"])/".worker-pid").exists,True)
    assert all(j["status"]=="cancelled" for j in call("swarm_cancel",id=sw["id"])["jobs"])
    assert not call("list")["jobs"]
    print("PASS swarm MCP review, same-provider variants, parallel execution, limits, isolation and cancellation")
    for proc in (server,second):
        proc.stdin.close()
        proc.wait(timeout=3)
    print("PASS all four MCP workers, scoped results, clean cancellation, no focus change")

    tm("send-keys","-t",first,"Enter")
    wait(active,"codex")
    print("PASS active agent exit recovery")
    for name in ["opencode","agy",""]:
        tm("send-keys","-t",preview(),"Enter")
        wait(active,name)
    wait(lambda: "Start an agent" in tm("capture-pane","-p","-t",side), True)
    assert sidebar_has("Ctrl+a [") and sidebar_has("Ctrl+a ]"),tm("capture-pane","-pt",side)
    time.sleep(1.6)
    assert active()==""
    before=git("worktree","list","--porcelain")
    popup("n")
    wait(lambda:shown("New Git worktree"),True)
    modal("Space")
    modal("Escape")
    assert git("worktree","list","--porcelain")==before
    popup("n")
    modal("Space")
    modal("Right")
    wait(lambda:shown("vendor/sample"),True)
    modal("Left")
    modal("c")
    wait(lambda:shown("opus"),True)
    modal("Down")
    modal("Right")
    wait(lambda:shown("Effort"),True)
    modal("Left")
    modal("Right")
    modal("Up")
    modal("Enter")
    wait(active,"claude")
    assert field("@aimux_model",preview())=="opus"
    assert field("@aimux_effort",preview())=="max"
    wait(lambda:"--model opus --effort max" in tm("capture-pane","-pJ","-t",preview()),True)
    launched=preview()
    rootdir=pathlib.Path(field("pane_current_path",launched))
    assert rootdir.parent.resolve()==(base/"data/aimux/worktrees").resolve() and rootdir.name.startswith("opus-max-"),rootdir
    meta=json.loads(base64.urlsafe_b64decode(field("@aimux_fork",launched)+"==="))
    assert pathlib.Path(meta["Dir"]).resolve()==rootdir.resolve() and not meta["Parent"]
    assert meta["Branch"]=="aimux/"+rootdir.name and git("branch","--list",meta["Branch"])
    assert (rootdir/"notes").read_bytes()==(project/"notes").read_bytes()
    check_focus()
    sidekey("x")
    wait(active,"")
    wait(lambda:sidebar_has("Deleted worktree + branch"),True)
    assert not rootdir.exists() and not git("branch","--list",meta["Branch"])
    assert not (base/"data/aimux/records"/(rootdir.name+".json")).exists()
    assert (project/"notes").read_text()=="changed" and (project/"new file").read_text()=="extra"
    check_focus()
    def close_candidate():
        popup("n")
        modal("Space")
        modal("Enter")
        wait(active,"claude")
        wait(lambda:sidebar_has("q quit"),True)
        path=pathlib.Path(field("pane_current_path",preview()))
        (path/"draft").write_text("save this")
        sidekey("x")
        wait(lambda:sidebar_has("Worktree has changes"),True)
        assert sidebar_has("aimux/"+path.name) and sidebar_has("Close and archive")
        return path
    kept=close_candidate()
    sidekey("Enter")
    wait(lambda:sidebar_has("q quit"),True)
    assert active()=="claude" and kept.is_dir()
    sidekey("x")
    wait(lambda:sidebar_has("Worktree has changes"),True)
    sidekey("n")
    wait(active,"")
    wait(lambda:sidebar_has("Start an agent"),True)
    assert (kept/"draft").read_text()=="save this" and git("branch","--list","aimux/"+kept.name)
    archived=close_candidate()
    sidekey("y")
    wait(active,"")
    wait(lambda:sidebar_has("w then u"),True)
    assert not archived.exists() and not git("branch","--list","aimux/"+archived.name)
    assert (base/"data/aimux/recovery"/archived.name/"draft").read_text()=="save this"
    changed=close_candidate()
    (changed/"late-edit").write_text("preserve me")
    sidekey("y")
    wait(active,"")
    wait(lambda:sidebar_has("Kept worktree"),True)
    assert (changed/"late-edit").read_text()=="preserve me" and git("branch","--list","aimux/"+changed.name)
    print("PASS automatic unchanged worktree removal, cancel, keep, archive and edits during confirmation")
    popup("n")
    modal("a")
    wait(lambda:shown("Mock High"),True)
    modal("Down")
    modal("Right")
    wait(lambda:shown("Effort"),True)
    modal("Enter")
    wait(active,"agy")
    assert pathlib.Path(field("pane_current_path",preview())).resolve()==project.resolve()
    assert field("@aimux_model",preview())=="mock-high" and field("@aimux_effort",preview())=="high"
    check_focus()
    sidekey("x")
    wait(active,"")
    popup("n")
    modal("Enter")
    wait(active,"agy")
    assert field("@aimux_model",preview())=="mock-high" and field("@aimux_effort",preview())=="high"
    check_focus()
    sidekey("x")
    wait(active,"")
    sidekey("c")
    wait(active,"claude")
    assert pathlib.Path(field("pane_current_path",preview())).resolve()==project.resolve()
    assert field("@aimux_model",preview())=="opus" and field("@aimux_effort",preview())=="max"
    check_focus()
    sidekey("x")
    wait(active,"")
    print("PASS new-agent worktree toggle, nested models, remembered provider, per-CLI quick launch and cancel")
    # Drive status changes on two real PTYs with another project's agents parked.
    tm("set","-g","status-right","keep-#{session_name}")
    def pending(n):
        wait(lambda:field("@aimux_pending","one:"),str(n))
    def change(id,msg):
        tm("send-keys","-t",id,msg,"Enter")
    def status_right():
        return tm("show-options","-Av","-t","one","status-right")
    launch("c","claude")
    source=preview()
    press("Enter")
    wait(lambda:field("pane_id"),source)
    wait(lambda:sidebar_has("\uf110"),True)
    change(source,"waiting for approval")
    wait(lambda:sidebar_has("\uf059"),True)
    pending(0)
    press("C-Left")
    launch("d","codex")
    target=preview()
    press("Enter")
    wait(lambda:field("pane_id"),target)
    wait(lambda:sidebar_has("\uf110"),True)
    press("C-a","m")
    tm("select-window","-t","one:nvim")
    press("C-a","i")
    assert field("window_name","one:")=="nvim"
    stream.clear()
    change(target,"API error: test")
    pending(1)
    wait(lambda:shown("codex-1 error"),True)
    assert status_right()=="AI #{@aimux_pending} · keep-#{session_name}",status_right()
    assert field("@aimux_pending","two:")=="0"
    assert field("window_name","one:")=="nvim"
    press("C-a","i")
    wait(lambda:field("window_name","one:"),"aimux")
    wait(lambda:field("pane_id"),target)
    pending(0)
    assert field("window_zoomed_flag")=="1"
    assert tm("show-options","-q","-t","one","status-right")==""
    print("PASS focused suppression, scoped alert, status inheritance, inbox jump and zoom")
    press("C-a","c")
    wait(lambda:field("pane_id"),side)
    tm("set","-t","one","status-right","local-right")
    change(target,"Working (esc to interrupt)")
    wait(lambda:sidebar_has("\uf110"),True)
    change(target,"Ready")
    pending(1)
    change(source,"API error: retry")
    pending(2)
    assert sidebar_has("●")
    sidekey("Up")
    time.sleep(1.8)
    pending(2)
    sidekey("i")
    wait(lambda:field("pane_id"),source)
    pending(1)
    press("C-a","i")
    wait(lambda:field("pane_id"),target)
    pending(0)
    assert status_right()=="local-right"
    print("PASS unread survives preview, errors before completions, local status format restored")
    press("C-Left")
    check_focus()
    def open_tasks(title):
        # A delivery can finish before its dialog releases the sidebar PTY.
        wait(lambda:field("window_zoomed_flag")=="0" and sidebar_has("t task"),True)
        stream.clear()
        sidekey("t")
        wait(lambda:shown(title),True)
    def manual_pane():
        return tm("list-panes","-a","-f","#{==:#{@aimux_job},"+side+"}","-F","#{pane_id}")
    change(target,"receiver")
    wait(lambda:field("bracket_paste_flag",target),"1")
    wait(lambda:"unsent draft" in tm("capture-pane","-pt",target),True)
    tm("send-keys","-t",side,"-l","something")
    wait(lambda:sidebar_has("something") and sidebar_has("Enter paste only"),True)
    sidekey("Enter")
    wait(lambda:sidebar_has("Nothing sent"),True)
    assert sidebar_has("something") and not received.exists()
    sidekey("Escape")
    wait(lambda:sidebar_has("t task"),True)
    print("PASS rapid sidebar typing stays local with an occupied agent prompt")
    tm("set-buffer","-b","untouched","prior clipboard")
    open_tasks("New task")
    wait(lambda:sidebar_has("Task history"),True)
    rows=tm("capture-pane","-pt",side).splitlines()
    bottom=next(i for i,line in enumerate(rows) if "╰─" in line)
    assert "────" in rows[bottom-3] and "Enter use selection" in rows[bottom-2] and "Task history" in rows[bottom-1],rows
    modal("Tab")
    wait(lambda:shown("No saved tasks"),True)
    modal("n")
    modal("d")
    wait(lambda:shown("smoke-codex"),True)
    modal("Down")
    modal("Right")
    wait(lambda:shown("Effort"),True)
    modal("Down")
    modal("Enter")
    wait(lambda:shown("New worktree"),True)
    modal("Enter")
    wait(lambda:shown("Enter instructions first"),True)
    modal("Audit the parser")
    # Native tmux bindings must still work while the draft owns the terminal.
    assert sidebar_has("Audit the parser") and sidebar_has("╭─ task ")
    for key in ("w","s"):
        stream.clear()
        press("C-a",key)
        wait(lambda:shown("(attached)"),True)
        press("q")
        wait(lambda:sidebar_has("Audit the parser"),True)
    press("C-a","l")
    wait(lambda:field("window_name","one:")!="aimux",True)
    press("C-a","l")
    wait(lambda:field("pane_id","one:"),side)
    tm("bind-key","F2","switch-client","-t","two")
    press("C-a","F2")
    wait(lambda:tm("list-clients","-F","#{session_name}"),"two")
    press("C-a","L")
    wait(lambda:tm("list-clients","-F","#{session_name}"),"one")
    tm("unbind-key","F2")
    assert field("pane_id","one:")==side and sidebar_has("Audit the parser")
    print("PASS tmux window and session switching preserves the task draft")
    modal("AltEnter")
    modal("Report the result")
    assert not manual_pane()
    modal("Enter")
    wait(lambda:bool(manual_pane()),True)
    taskpane=manual_pane()
    wait(lambda:field("@aimux_job_state",taskpane),"completed")
    check_focus()
    assert preview()==target
    tdir=pathlib.Path(field("pane_current_path",taskpane))
    assert tdir.name.startswith("smoke-codex-high-") and tdir.name.removeprefix("smoke-codex-high-").isdigit(),tdir
    assert field("@aimux_model",taskpane)=="smoke-codex"
    assert field("@aimux_effort",taskpane)=="high"
    def result(id):
        import base64
        return base64.urlsafe_b64decode(field("@aimux_result",id)+"===").decode()
    output=result(taskpane)
    assert "--model smoke-codex" in output and 'model_reasoning_effort="high"' in output and "Audit the parser\nReport the result" in output,output
    pending(1)
    wait(lambda:sidebar_has("└─ ▶ "+chr(0xf121)+" ● \uf126"),True)
    assert field("@aimux_job",taskpane)==side
    assert field("@aimux_fork",target)
    sidekey("Down")
    wait(preview,taskpane)
    check_focus()
    stream.clear()
    sidekey("b")
    wait(lambda:shown("Choose an agent"),True)
    assert not shown("opencode-1")
    modal("Enter")
    wait(lambda:shown("Send to codex-1"),True)
    assert shown("Outgoing message")
    modal("Enter")
    wait(lambda:shown("Nothing sent. Could not confirm that codex-1's prompt is empty"),True)
    assert not received.exists() and manual_pane()==taskpane
    assert "unsent draft" in tm("capture-pane","-pt",target)
    tm("send-keys","-t",target,"?")
    modal("Enter")
    wait(lambda:shown("Agent needs input"),True)
    assert not received.exists()
    modal("Escape")
    modal("Escape")
    check_focus()
    assert manual_pane()==taskpane
    tm("send-keys","-t",target,"~")
    wait(lambda:tm("capture-pane","-pt",target),"› Ask Codex to do anything")
    stream.clear()
    sidekey("b")
    wait(lambda:shown("Choose an agent"),True)
    modal("Up")
    modal("Down")
    modal("Enter")
    modal("Address the findings")
    modal("AltEnter")
    modal("Leave $(touch nope) alone")
    modal("Tab")
    modal("Down")
    modal("Enter")
    wait(lambda:received.exists() and received.read_bytes().endswith(b"\x1b[201~\r"),True)
    wait(lambda:sidebar_has("Sent to codex-1"),True)
    wire=received.read_bytes()
    assert wire.startswith(b"\x1b[200~Task result from Codex") and wire.count(b"\r")==1,wire
    assert b"Audit the parser\n> Report the result" in wire and b"Address the findings\nLeave $(touch nope) alone" in wire,wire
    assert not (project/"nope").exists()
    assert tm("show-buffer","-b","untouched")=="prior clipboard"
    assert "aimux-send-" not in tm("list-buffers","-F","#{buffer_name}")
    wait(manual_pane,"")
    wait(preview,target)
    check_focus()
    pending(0)
    assert tdir.is_dir()
    print("PASS send back dismisses the worker, retains the checkout and keeps sidebar focus")
    open_tasks("New task")
    modal("Tab")
    wait(lambda:shown("Task history"),True)
    modal("Enter")
    wait(lambda:shown("completed"),True)
    wait(lambda:shown("Audit the parser"),True)
    modal("r")
    wait(lambda:shown("Same checkout"),True)
    modal("Inspect again")
    modal("Enter")
    wait(lambda:bool(manual_pane()),True)
    taskpane=manual_pane()
    wait(lambda:"Inspect again" in result(taskpane),True)
    pending(1)
    sidekey("Down")
    wait(preview,taskpane)
    sidekey("x")
    wait(manual_pane,"")
    open_tasks("New task")
    modal("Tab")
    wait(lambda:shown("Task history"),True)
    modal("Enter")
    wait(lambda:shown("Inspect again"),True)
    modal("b")
    wait(lambda:shown("Choose an agent"),True)
    modal("Enter")
    wait(lambda:shown("Send to codex-1"),True)
    modal("Enter")
    wait(lambda:received.read_bytes().count(b"\x1b[201~\r"),2)
    wait(lambda:sidebar_has("Sent to codex-1"),True)
    assert b"Inspect again" in received.read_bytes()[len(wire):]
    assert b"Wait for my approval" in received.read_bytes()[len(wire):]
    check_focus()
    open_tasks("New task")
    modal("Tab")
    wait(lambda:shown("Task history"),True)
    modal("Enter")
    wait(lambda:shown("Inspect again"),True)
    print("PASS send back from saved history with no worker pane")
    modal("R")
    wait(lambda:shown("Same checkout"),True)
    modal("Enter")
    wait(lambda:bool(manual_pane()),True)
    taskpane=manual_pane()
    wait(lambda:field("@aimux_job_state",taskpane),"completed")
    assert pathlib.Path(field("pane_current_path",taskpane))==tdir
    assert "Inspect again" in result(taskpane)
    check_focus()
    (tdir/"task-file").write_text("manual")
    pending(1)
    sidekey("Down")
    wait(preview,taskpane)
    open_tasks("completed")
    modal("m")
    wait(lambda:shown("task-file"),True)
    assert not (project/"task-file").exists()
    modal("q")
    pending(0)
    sidekey("Up")
    wait(preview,target)
    open_tasks("New task")
    modal("Tab")
    wait(lambda:shown("Task history"),True)
    modal("b")
    wait(lambda:shown("Choose an agent"),True)
    modal("Enter")
    wait(lambda:shown("Send to codex-1"),True)
    modal("Enter")
    wait(lambda:received.read_bytes().count(b"\x1b[201~\r"),3)
    wait(manual_pane,"")
    wait(preview,target)
    check_focus()
    assert (tdir/"task-file").read_text()=="manual"
    print("PASS history send dismisses parked worker and preserves unmerged files")
    open_tasks("New task")
    modal("d")
    wait(lambda:shown("smoke-codex"),True)
    modal("Right")
    wait(lambda:shown("Effort"),True)
    modal("Enter")
    wait(lambda:shown("New worktree"),True)
    modal("CtrlW")
    wait(lambda:shown("Shared checkout"),True)
    modal("Escape")
    assert not manual_pane()
    open_tasks("New task")
    modal("d")
    wait(lambda:shown("smoke-codex"),True)
    modal("Right")
    wait(lambda:shown("Effort"),True)
    modal("Enter")
    wait(lambda:shown("New worktree"),True)
    modal("CtrlW")
    modal("fail-test-job")
    modal("Enter")
    wait(lambda:bool(manual_pane()),True)
    failed=manual_pane()
    wait(lambda:field("@aimux_job_state",failed),"failed")
    assert pathlib.Path(field("pane_current_path",failed)).resolve()==project.resolve()
    assert "test failure" in result(failed)
    pending(1)
    check_focus()
    sidekey("Down")
    wait(preview,failed)
    open_tasks("failed")
    wait(lambda:shown("test failure"),True)
    modal("q")
    pending(0)
    sidekey("x")
    wait(manual_pane,"")
    print("PASS task launch, model, effort, multiline, revision, recovery, retry, review, cancel and shared failure")
    def open_swarm():
        stream.clear()
        sidekey("s")
        wait(lambda:shown("New swarm"),True)
        wait(lambda:sidebar_has("Esc cancel"),True)
        rows=tm("capture-pane","-pt",side).splitlines()
        bottom=next(i for i,line in enumerate(rows) if "╰─" in line)
        assert any("Describe the shared objective" in line for line in rows[:bottom-2]),rows
        assert "Space toggle" in rows[bottom-2] and "Esc cancel" in rows[bottom-1],rows
    open_swarm()
    modal("Up")  # Mode wraps to Delivery.
    wait(lambda:sidebar_has("change delivery"),True)
    modal("Left")
    wait(lambda:sidebar_has("Summarize & Continue"),True)
    modal("Right")
    wait(lambda:sidebar_has("Manual"),True)
    modal("Down")
    modal("Right")
    wait(lambda:shown("Review"),True)
    modal("Down")
    modal("Right")
    wait(lambda:shown("opus"),True)
    modal("Left")
    modal("+")
    wait(lambda:shown("3 workers"),True)
    modal("-")
    modal("Tab")
    modal("Verify the parser")
    modal("AltEnter")
    modal("Include examples")
    modal("Enter")
    wait(lambda:len(manual_pane().splitlines()),2)
    pending(2)
    members=sorted(manual_pane().splitlines(),key=lambda x:int(x[1:]))
    assert all("Independent review only" in result(i) and "Include examples" in result(i) for i in members)
    assert preview()==target
    check_focus()
    wait(lambda:sidebar_has("2/2"),True)
    wait(lambda:tm("capture-pane","-pt",side).count("q quit")==1,True)
    wait(lambda:shown("2/2 complete"),True)
    sidekey("Down")
    wait(lambda:sidebar_has("Enter compare"),True)
    sidekey("Space")
    wait(lambda:sidebar_has("●2"),True)
    sidekey("Space")
    wait(lambda:sidebar_has("●2"),False)
    first_dir=pathlib.Path(field("pane_current_path",members[0]))
    second_dir=pathlib.Path(field("pane_current_path",members[1]))
    (first_dir/"reviewfile").write_text("swarm-file\n")
    stream.clear()
    sidekey("Enter")
    wait(lambda:shown("2/2 finished"),True)
    modal("d")
    wait(lambda:shown("swarm-file"),True)
    modal("Escape")
    modal("m")
    wait(lambda:shown("Merge changes"),True)
    modal("q")
    modal("b")
    wait(lambda:shown("Choose an agent"),True)
    modal("Enter")
    wait(lambda:shown("Send to codex-1"),True)
    modal("Enter")
    wait(manual_pane,"")
    wait(lambda:received.read_bytes().count(b"\x1b[201~\r"),4)
    bundle=received.read_bytes().split(b"\x1b[200~")[-1]
    assert b"Swarm results from" in bundle and b"delegated by claude" in bundle and b"delegated by codex" in bundle
    wait(second_dir.exists,False)
    assert (first_dir/"reviewfile").exists() and not (project/"reviewfile").exists()
    wait(preview,target)
    check_focus()
    pending(0)
    print("PASS swarm creation, nested fold, comparison, diff, merge review, bundled send and cleanup")
    open_swarm()
    assert shown("Review")
    modal("Left")
    modal("Enter")
    modal("Competing approaches")
    modal("Enter")
    wait(lambda:len(manual_pane().splitlines()),2)
    pending(2)
    competitors=[pathlib.Path(field("pane_current_path",i)) for i in manual_pane().splitlines()]
    assert all("Independent review only" not in result(i) for i in manual_pane().splitlines())
    sidekey("Down")
    stream.clear()
    sidekey("x")
    wait(lambda:shown("Stop and dismiss"),True)
    modal("n")
    assert len(manual_pane().splitlines())==2
    modal("x")
    modal("y")
    wait(manual_pane,"")
    pending(0)
    check_focus()
    for checkout in competitors:
        wait(checkout.exists,False)
        assert not git("branch","--list","aimux/"+checkout.name)
    print("PASS saved swarm configuration, compete mode and confirmed dismissal")
    wait(preview,target)
    tm("send-keys","-t",target,"?")
    open_tasks("New task")
    modal("d")
    wait(lambda:shown("smoke-codex"),True)
    modal("Right")
    wait(lambda:shown("Effort"),True)
    modal("Enter")
    wait(lambda:shown("New worktree"),True)
    modal("Up")
    wait(lambda:sidebar_has("change delivery"),True)
    modal("Right")
    wait(lambda:shown("Summarize & Wait for Approval"),True)
    modal("Down")
    modal("progress-test")
    modal("Enter")
    wait(lambda:bool(manual_pane()),True)
    auto=manual_pane()
    import base64
    wait(lambda:"Edit parser.go" in base64.urlsafe_b64decode(field("@aimux_progress",auto)+"===").decode(),True)
    wait(lambda:field("@aimux_job_state",auto),"completed")
    assert result(auto)=="Parser verified"
    def submissions():
        return received.read_bytes().count(b"\x1b[201~\r")
    time.sleep(3.5)
    assert submissions()==4 and manual_pane()==auto
    tm("send-keys","-t",target,"!")
    wait(submissions,5)
    wait(manual_pane,"")
    reply=received.read_bytes().split(b"\x1b[200~")[-1]
    assert b"Parser verified" in reply and b"Wait for my approval" in reply and b"item.completed" not in reply
    check_focus()
    pending(0)
    print("PASS streaming tool activity, approval queue, auto-summary and cleanup")
    open_swarm()
    modal("CtrlD")
    modal("CtrlD")
    wait(lambda:shown("Summarize & Continue"),True)
    modal("Tab")
    modal("Check the parser in parallel")
    modal("Enter")
    wait(lambda:len(manual_pane().splitlines()),2)
    wait(submissions,6)
    wait(manual_pane,"")
    pending(0)
    reply=received.read_bytes().split(b"\x1b[200~")[-1]
    assert b"summarize them for me" in reply and b"continue the following task" in reply and b"delegated by claude" in reply and b"delegated by codex" in reply
    check_focus()
    print("PASS one consolidated auto-continue turn for the swarm")
    assert preview()==target
    prior=received.read_bytes()
    tm("send-keys","-t",side,"-l","test this")
    wait(lambda:sidebar_has("test this") and sidebar_has("Enter paste only"),True)
    assert received.read_bytes()==prior
    sidekey("Enter")
    wait(lambda:field("pane_id"),target)
    time.sleep(.3)
    assert received.read_bytes()==prior+b"\x1b[200~test this\x1b[201~"
    press("C-Left")
    check_focus()
    print("PASS recovered draft moves to the agent without submitting a turn")
    sidekey("C-c")
    wait(lambda:field("window_name","one:")!="aimux",True)
    change(source,"waiting for approval")
    pending(1)
    press("C-a","i")
    wait(lambda:field("window_name","one:"),"aimux")
    wait(lambda:field("pane_id"),source)
    pending(0)
    side=field("@aimux_sidebar")
    wait(lambda:field("@aimux_watch","one:"),"")
    press("C-Left")
    sidekey("x")
    wait(lambda:field("window_id",target)==field("window_id",side),True)
    sidekey("x")
    wait(active,"")
    print("PASS parked notification and reopening directly to unread agent")
    press("q")
    wait(lambda: field("window_name","one:")=="aimux",False)
    assert tm("list-panes","-t","two:aimux","-f","#{@aimux_provider}","-F","#{@aimux_provider}")=="opencode"
    print("PASS closing one project leaves the other untouched")
    tm("select-pane","-t",side2)
    tm("send-keys","-t",side2,"C-c")
    wait(lambda:field("window_name","two:"),"console")
    assert len(tm("list-panes","-a","-f","#{@aimux_provider}").splitlines())==3
    print("PASS parking keeps a single-window session alive")
    # Focus reports from a real PTY. Stub the macOS boundary to avoid live banners.
    tm("set","-g","focus-events","on")
    tm("set","-g","status-right","#(AIMUX_COUNTS=#{q:@aimux_counts} echo test)")
    def counts(session):
        return field("@aimux_counts",session+":")
    def notify_events():
        if not (base/"notifications").exists():return []
        return (base/"notifications").read_text().splitlines()
    def focus(value):
        os.write(master,b"\x1b[I" if value else b"\x1b[O")
        wait(lambda:"focused" in tm("list-clients","-F","#{client_flags}").split(","),value)
    def global_popup():
        stream.clear()
        press("C-a","I")
        wait(lambda:shown("All projects"),True)
        assert tm("list-clients","-F","#{window_name}")=="aimux-inbox"
    tm("set","-ut","one","status-right")
    tm("select-window","-t","one:nvim")
    open_window()
    wait(lambda:field("window_name","one:")=="aimux",True)
    wait(active,"claude")
    side=field("@aimux_sidebar")
    top=preview()
    wait(lambda:counts("one"),"1:0:0")
    press("Enter")
    wait(lambda:field("pane_id"),top)
    press("C-a","m")
    wait(lambda:field("window_zoomed_flag"),"1")
    focus(False)
    change(top,"Ready")
    pending(1)
    wait(lambda:counts("one"),"0:0:1")
    if sys.platform=="darwin":
        wait(lambda:len(notify_events()),1)
        assert "claude-1 finished" in notify_events()[0] and "Ready" not in notify_events()[0]
    time.sleep(1.7)
    pending(1)
    focus(True)
    pending(0)
    wait(lambda:counts("one"),"0:0:0")
    assert status_right()=="#(AIMUX_COUNTS=#{q:@aimux_counts} echo test)"
    before=len(notify_events())
    print("PASS focus-aware zoomed completion, native notification boundary and Powerline counters")
    # Two events in parked project two. Jump to the lower-priority one.
    others=tm("list-panes","-a","-f","#{==:#{@aimux_owner},"+field("session_id","two:")+"}","-F","#{pane_id}").splitlines()
    wait(lambda:counts("two"),"3:0:0")
    change(others[0],"waiting for approval")
    wait(lambda:field("@aimux_pending","two:"),"1")
    change(others[1],"Ready")
    wait(lambda:counts("two"),"1:1:1")
    assert len(notify_events())==before
    global_popup()
    wait(lambda:shown("needs input") and shown("finished"),True)
    modal("Escape")
    assert field("pane_id")==top and field("window_zoomed_flag")=="1"
    global_popup()
    modal("Down")
    modal("Enter")
    wait(lambda:tm("list-clients","-F","#{session_name}"),"two")
    wait(lambda:field("pane_id","two:aimux"),others[1])
    wait(lambda:field("@aimux_pending","two:"),"1")
    global_popup()
    modal("Enter")
    wait(lambda:field("pane_id","two:aimux"),others[0])
    wait(lambda:field("@aimux_pending","two:"),"0")
    change(top,"API error: retry")
    pending(1)
    global_popup()
    modal("Enter")
    wait(lambda:tm("list-clients","-F","#{session_name}"),"one")
    wait(lambda:field("pane_id"),top)
    pending(0)
    assert field("window_zoomed_flag")=="1" and len(notify_events())==before
    global_popup()
    wait(lambda:shown("No unread agents"),True)
    modal("q")
    print("PASS global inbox exact jump, parked project, zoom and foreground suppression")
    stream.clear()
    press("C-a","n")
    wait(lambda:shown("New agent"),True)
    modal("Escape")
    wait(lambda:field("pane_id"),top)
    assert field("pane_id")==top and field("window_zoomed_flag")=="1"
    stream.clear()
    press("C-a","n")
    wait(lambda:shown("New agent"),True)
    modal("Enter")
    wait(lambda:preview()!=top and bool(preview()),True)
    assert field("pane_id")==preview() and field("window_zoomed_flag")=="1"
    print("PASS Ctrl-a n zoomed picker, cancel and default launch")
    # A project can be parked at the time it is killed. A new session
    # with the same name and another project's parked panes must survive.
    tm("new-session","-d","-s","closing","-n","aimux","-c",str(project),binary,"sidebar")
    wait(lambda:field("@aimux_active","closing:aimux"),"claude-1")
    origin=preview("closing:aimux")
    closing_side=field("@aimux_sidebar","closing:aimux")
    old=field("session_id",origin)
    proc,invoke=connect(origin)
    ended=invoke("swarm_spawn",mode="review",task="Review before closing",workers=specs)
    invoke("swarm_wait",id=ended["id"])
    ended_dirs=[pathlib.Path(j["directory"]) for j in ended["jobs"]]
    job=invoke("spawn",provider="codex",task="slow")
    pidfile=pathlib.Path(job["directory"])/".worker-pid"
    wait(pidfile.exists,True)
    worker_pid=int(pidfile.read_text())
    record=pathlib.Path(job["directory"])/"saved-edits"
    record.write_text("keep me")
    proc.stdin.close()
    proc.wait(timeout=3)
    tm("send-keys","-t",closing_side,"C-c")
    wait(lambda:field("session_name",origin),"_aimux")
    def owned(sid):
        return tm("list-panes","-a","-f","#{==:#{@aimux_owner},"+sid+"}","-F","#{pane_id} #{pane_pid}")
    survivor=field("session_id","two:")
    live=owned(survivor)
    assert live and origin in owned(old) and job["id"] in owned(old)
    assert tm("show-hooks","-g","session-closed").count("@aimux_cleanup_exe")==1
    assert all(p.exists() for p in ended_dirs)
    tm("kill-session","-t","=closing",";","new-session","-d","-s","closing","-n","aimux","-c",str(project),"/bin/sh","-i")
    for checkout in ended_dirs:
        wait(checkout.exists,False)
    tm("send-keys","-t","closing:aimux","exec "+shlex.quote(binary)+" sidebar","Enter")
    wait(lambda:owned(old),"")
    wait(worker_stopped,True)
    wait(lambda:field("@aimux_active","closing:aimux"),"claude-1")
    assert field("session_id","closing:")!=old and owned(survivor)==live
    assert record.read_text()=="keep me" and (base/".claude/history.jsonl").exists()
    print("PASS session close stops only its parked agents and worker processes, cleans unchanged swarm trees, preserves edits, history and same-name restart")
    # Keep two other projects alive. Confirm only in the attached project.
    press("C-a","c")
    wait(lambda:field("pane_id"),side)
    sid=field("session_id",side)
    proc,invoke=connect(preview())
    job=invoke("spawn",provider="codex",task="slow")
    pidfile=pathlib.Path(job["directory"])/".worker-pid"
    wait(pidfile.exists,True)
    worker_pid=int(pidfile.read_text())
    proc.stdin.close()
    proc.wait(timeout=3)
    original=owned(sid)
    assert len(original.splitlines())>=3
    for cancel in ("Escape","Enter","n"):
        stream.clear()
        sidekey("q")
        wait(lambda:shown("Quit AIMux in one?"),True)
        wait(lambda:sidebar_has("Running workers") and sidebar_has("y stop all and quit"),True)
        modal(cancel)
        time.sleep(.45)
        assert owned(sid)==original and not worker_stopped()
    stream.clear()
    sidekey("q")
    wait(lambda:shown("Quit AIMux in one?"),True)
    modal("y")
    wait(lambda:owned(sid),"")
    wait(worker_stopped,True)
    wait(lambda:"aimux" not in tm("list-windows","-t","one","-F","#{window_name}").splitlines(),True)
    assert owned(survivor)==live and pidfile.exists()
    assert counts("one")=="0:0:0" and field("@aimux_watch","one:")==""
    assert field("@aimux_pending","one:")=="0"
    press("C-a","c")
    wait(active,"claude")
    assert preview() not in original.split() and tm("list-windows","-t","one","-F","#{window_name}").splitlines()[1]=="aimux"
    print("PASS q asks only for live work, cancels safely, stops all project agents and workers and reopens fresh")
    side=field("@aimux_sidebar")
    first=preview()
    width=field("pane_width",side)
    launch("a","agy")
    closing=preview()
    tm("set-hook","-g","after-resize-pane[99]","set-option -g @test_resized 1")
    press("x")
    wait(preview,first)
    wait(lambda:closing not in owned(sid).split(),True)
    check_focus()
    assert field("pane_width",side)==width
    assert tm("show-options","-gqv","@test_resized")==""
    assert clean_sidebar()
    print("PASS closing agy swaps the preview without rebuilding the split or moving focus")
except Exception:
    print("last terminal output",bytes(stream[-750:]))
    print(tm("list-panes","-a","-F","#{session_name}:#{window_name} #{pane_id} #{pane_current_command} #{pane_width}x#{pane_height} #{@aimux_owner} #{@aimux_provider} #{@aimux_sidebar} #{window_zoomed_flag}"))
    for pane in tm("list-panes","-a","-F","#{pane_id}").splitlines():
        print(pane,tm("capture-pane","-p","-t",pane))
    raise
finally:
    tm("kill-server")
    if client: client.wait(timeout=3)
    tmp.cleanup()
