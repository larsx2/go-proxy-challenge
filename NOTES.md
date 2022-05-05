# Fly Challenge Notes

# Setup: Fly

As a way to get more familiar with the Fly platform, I used the dev box recommended in `BPF.md`. 

Most of the testing was performed using `tmux` and opening multiples panes inside the vm session as can be seen in a video below.

You can run `bash fly-setup.sh` to spin up the dev vm and afterwards I did the following commands:
- `apt update && apt install vim tmux iproute2 ncat -y`

Login using `ssh` or just `fly ssh console`, open a new tmux session `tmux new -s fly` and open a pane for running the proxy and another one for doing the `ncat` connections to it.

For the code I normally use something like `ssh -A` with key forwarding so I can pull directly from my private `github` repository.

# Part 1: TCP Proxy

> Along with your code, include a `NOTES.md`that goes over:

> - a short summary of what you built
> - how you add hot config reloading that doesn't break existing connections
> - what might break if your proxy were under heavy load
> - what, if anything, you'd improve if you had more time

### Summary


The general approach for this part of the exercise was to build a service that creates one listener for every port associated with an application and uses a round-robin strategy per listenter to ensure load balancing for all incoming port connections.

The code for this proxy lives in `internal/proxy` and the round-robin target pool is found in `internal/target` .

Please bear in mind, this `v1` proxy was the first attempt and does not support hot config reloading. However, the `v2` that is explained in the second part of this document has a working implementation of it, a “cleaner" code base and the `bpf` implementation for socket steering.

NOTE: The `v2` code base actually does all `v1` was supposed to and more (with one listener :D).

### On Hot Config Reloading


This is implemented in the `internal/proxy/v2` codebase that uses BPF socket steering and can be run using `cmd/proxyv2/main.go`. Please refer to the second part of this document to see the integral service with hot config reloading and all the jazz.

The `v2` supports adding, removing ports to existing apps and even creating new apps with new ports. The code does not support conflicting ports.

For example, you can add this to the existing config and expect it to work

```other
# Add a new app with new ports and targets
...
{
  "Name": "foobar",
  "Ports": [9000],
  "Targets": [
    "tcp-echo.fly.dev:5001",
    "tcp-echo.fly.dev:5002"
  ]
}
...

$ go run cmd/proxyv2/main.go
...

$ nc localhost 9000
```


### Breaking Scenarios

- Some editors (i.e. Vim) cause different sequence of `fsnotify` events that might render the watcher useless. That's the reason I used mostly `nano` for testing hot config reloading
- It was a big pain to get the socket fd from a listener, at the end of the day `net.SyscallConn` saved the day with the `RawConn.Control` .
- The hot config reloading does not work in `v1` since all the effort went to `v2`

### Improvements

- Organize the code better I guess, I was completly focused on the BPF stuff since it got me super excited
- Stress testing and unit tests
- Identify potential bottlenecks that might impact throughput or leaks on memory
- An internal connection for live stats on everything around the service from connections, transferred bytes and failures
- Support more sockets instead of just one in `proxy_socket`
- Load the BPF program from the server instead of depending on `bpftool` for the load

# Part 2: BPF Steering

> Update the `NOTES.md` file from Part 1 to cover:

> - what you did to add BPF steering
> - how you'd update the BPF maps when configuration changes

### How does BPF steering works?

My goal with this part of the challenge was building a TCP Proxy that used Golang constructs as much as possible based on Jakub Sitnicki’s presentation. Most of the code is using Cilium `ebpf` library with the sole exception of the program loading which is using `bpftool.`

The C program is basically a ripoff from Jakub’s original, only replacing the `echo` references to `proxy` .

The artifacts are still being pinned under `/sys/fs/bpf` as followed:

- `/sys/fs/bpf/proxy_dispatch_prog` for the BPF program
- `/sys/fs/bpf/proxy_ports` for the BPF Port Map
- `/sys/fs/bpf/proxy_socket` for the BPF Socket Map
- `/sys/fs/bpf/proxy_dispatch_link` for the `nsnet` link attachment

The proxy server cli is stored under the `cmd/proxyv2/main.go` file while the source code can be found in `internal/proxy/v2`. It reuses the Target Pool from `v1` and the Config package.

## How to run it?

1. ### **First, let’s build the C program and load it to the Kernel.**

This can be done by just executing the following.

```bash
$ make

# Compile C code to ELF that will be loaded via bpftool
clang -O2 -target bpf -I/usr/local/include -c tools/proxy_dispatch.bpf.c -o tools/proxy_dispatch.o
# Load BPF program and pin it
bpftool prog load tools/proxy_dispatch.o /sys/fs/bpf/proxy_dispatch_prog
bpftool prog show pinned /sys/fs/bpf/proxy_dispatch_prog
40: sk_lookup  name echo_dispatch  tag da043673afd29081  gpl
        loaded_at 2022-05-05T10:12:09+0000  uid 0
        xlated 272B  jited 155B  memlock 4096B  map_ids 27,28
# Pin BPF maps to /sys/fs/bpf{ proxy_ports, proxy_socket }
/usr/local/go/bin/go run cmd/pinmaps/main.go
2022/05/05 10:12:10 Name=proxy_ports, ID=27
2022/05/05 10:12:10 Name=proxy_socket, ID=28
# Clean binary
rm tools/proxy_dispatch.o
```


There is nothing pretty on this part. It compiles a `proxy_dispatch.o` ELF which is then loaded to the Kernel using `bpftool`.

You can now see that the program and the BPF maps are pinned in `/sys/fs/bpf`

```bash
$ ls /sys/fs/bpf -1
proxy_dispatch_prog
proxy_ports
proxy_socket
```


Additionally, you can see here that the BPF maps are completely empty.

```bash
$ bpftool prog show
40: sk_lookup  name echo_dispatch  tag da043673afd29081  gpl
        loaded_at 2022-05-05T10:12:09+0000  uid 0
        xlated 272B  jited 155B  memlock 4096B  map_ids 27,28
        
$ bpftool map dump id 27
Found 0 elements

$ bpftool map dump id 28
key: 00 00 00 00  value: <no entry>
Found 0 elements
```


2. ### **Run the proxy server**


The TCP Proxy uses the `cilium/ebpf` library to load the pinned program and maps for its usage as well as cleaning things up when the server is shutdown.

```bash
$ /usr/local/go/bin/go run cmd/proxyv2/main.go

2022/05/05 10:17:51 [RELOAD] config...
2022/05/05 10:17:51 [BPF] added listening port 5001 (five-thousand)
2022/05/05 10:17:51 [BPF] added listening port 5200 (five-thousand)
2022/05/05 10:17:51 [BPF] added listening port 5300 (five-thousand)
2022/05/05 10:17:51 [BPF] added listening port 5400 (five-thousand)
2022/05/05 10:17:51 [BPF] added listening port 6001 (six-thousand)
2022/05/05 10:17:51 [BPF] added listening port 6200 (six-thousand)
2022/05/05 10:17:51 [BPF] added listening port 6300 (six-thousand)
2022/05/05 10:17:51 [BPF] added listening port 6400 (six-thousand)
2022/05/05 10:17:51 [BPF] added listening port 7001 (seven-thousand)
2022/05/05 10:17:51 [BPF] added listening port 7200 (seven-thousand)
2022/05/05 10:17:51 [BPF] added listening port 7300 (seven-thousand)
2022/05/05 10:17:51 [BPF] added listening port 7400 (seven-thousand)
2022/05/05 10:17:51 new listener on port 8080
```


Now this is the interesting part, the proxy server updated the BPF maps with the ports configured in the `config.json`. Let's take a look at the contents of the `proxy_ports` and `proxy_socket` maps after starting the server.

```bash
$  bpftool prog show
40: sk_lookup  name echo_dispatch  tag da043673afd29081  gpl
        loaded_at 2022-05-05T10:12:09+0000  uid 0
        xlated 272B  jited 155B  memlock 4096B  map_ids 27,28
        
$ bpftool map dump id 27
key: 71 17  value: 00
key: 89 13  value: 00
key: 84 1c  value: 00
key: 59 1b  value: 00
key: 9c 18  value: 00
key: e8 1c  value: 00
key: b4 14  value: 00
key: 20 1c  value: 00
key: 38 18  value: 00
key: 18 15  value: 00
key: 50 14  value: 00
key: 00 19  value: 00
Found 12 elements

$ bpftool map dump id 28
key: 00 00 00 00  value: 0b 00 00 00 00 00 00 00
Found 1 element
```


As we can see, the process metadata and the 12 ports defined in the configuration file are now assigned on their respective maps.

If we take a look at the `/sys/fs/bpf` file system we can see that now there is a `proxy_dispatch_link` that was the result of the `nsnet` attachment.

```bash
$ ls /sys/fs/bpf -1
proxy_dispatch_link
proxy_dispatch_prog
proxy_ports
proxy_socket
```


3. ### **Testing the service**


The most interesting app is the `six-thousand` one since it has a bad target that needs to be handled to avoid a bad experience for our clients.

Let's go for that one.

```json
{
  "Name": "six-thousand",
  "Ports": [
    6001,
    6200,
    6300,
    6400
  ],
  "Targets": [
    "tcp-echo.fly.dev:6001",
    "tcp-echo.fly.dev:6002",
    "bad.target.for.testing:6003"
  ]
},
```


```bash
# First terminal.

$ /usr/local/go/bin/go run cmd/proxyv2/main.go
2022/05/05 10:27:34 [RELOAD] config...
2022/05/05 10:27:34 [BPF] added listening port 5001 (five-thousand)
2022/05/05 10:27:34 [BPF] added listening port 5200 (five-thousand)
2022/05/05 10:27:34 [BPF] added listening port 5300 (five-thousand)
2022/05/05 10:27:34 [BPF] added listening port 5400 (five-thousand)
2022/05/05 10:27:34 [BPF] added listening port 6001 (six-thousand)
2022/05/05 10:27:34 [BPF] added listening port 6200 (six-thousand)
2022/05/05 10:27:34 [BPF] added listening port 6300 (six-thousand)
2022/05/05 10:27:34 [BPF] added listening port 6400 (six-thousand)
2022/05/05 10:27:34 [BPF] added listening port 7001 (seven-thousand)
2022/05/05 10:27:34 [BPF] added listening port 7200 (seven-thousand)
2022/05/05 10:27:34 [BPF] added listening port 7300 (seven-thousand)
2022/05/05 10:27:34 [BPF] added listening port 7400 (seven-thousand)
2022/05/05 10:27:34 new listener on port 8080
2022/05/05 10:27:38 [CONNECTED] target=tcp-echo.fly.dev:6001   # this is dst port 6001
2022/05/05 10:27:51 [CONNECTED] target=tcp-echo.fly.dev:6002   # this is dst port 6200
2022/05/05 10:28:00 [RECONNECT] 'bad.target.for.testing:6003' is not up, let me try with 'tcp-echo.fly.dev:6001'
2022/05/05 10:28:00 [SAVED CONNECT] 'tcp-echo.fly.dev:6001' worked!  # this is dst port 6300
2022/05/05 10:28:12 [CONNECTED] target=tcp-echo.fly.dev:6002   # this is dst port 6400
2022/05/05 10:28:25 [RECONNECT] 'bad.target.for.testing:6003' is not up, let me try with 'tcp-echo.fly.dev:6001'
2022/05/05 10:28:25 [SAVED CONNECT] 'tcp-echo.fly.dev:6001' worked!  # this is dst port 6001 again

----
# Second terminal.


$ nc localhost 6001
first attempt
FIRST ATTEMPT
^C

$ nc localhost 6200
second attempt
second attempt
^C

$ nc localhost 6300
this is the one that got saved!
THIS IS THE ONE THAT GOT SAVED!
^C

$ nc localhost 6400
we can see the round-robin strategy in action
we can see the round-robin strategy in action
^C

$ nc localhost 6001
great
GREAT
^C
```


Awesome! Let’s go with something trickier.

4. ### **Hot Config Reloading!**


For this test we are going to do the following:


1. Use `nano` to edit `config.json` and add a new port `6500` in app `six-thousand`
2. Verify that port `6500` is reachable and uses the round-robin target pool associated to the `six-thousand` app
3. Establish a connection to port `6001` and leavig open
4. Edit the `config.json` again and remove port `6001`
5. Verify the connection of step 3 is still active
6. Attempt to connecto to port `6001` and expect a connection refused

You know what, let’s make a 2-min video of this instead → [https://www.dropbox.com/s/r5xc83ri54ipffk/testing-proxy.mov?dl=0](https://www.dropbox.com/s/r5xc83ri54ipffk/testing-proxy.mov?dl=0)

Bear in mind that you can add more apps with ports and their targets.

5. ### Cleaning things up


To close the proxy server do a `CTRL-C` and you will see a message like the one below. The service automatically cleans the port entries in `proxy_ports` and the socket identifier in `proxy_socket` as well as removing the `netns` link.

This allows us to start and stop the server without having to worry about cleaning things up manually.

```bash
2022/05/05 10:48:45 [RELOAD] config...
2022/05/05 10:48:45 [BPF] added listening port 5001 (five-thousand)
2022/05/05 10:48:45 [BPF] added listening port 5200 (five-thousand)
2022/05/05 10:48:45 [BPF] added listening port 5300 (five-thousand)
2022/05/05 10:48:45 [BPF] added listening port 5400 (five-thousand)
2022/05/05 10:48:45 [BPF] added listening port 6001 (six-thousand)
2022/05/05 10:48:45 [BPF] added listening port 6200 (six-thousand)
2022/05/05 10:48:45 [BPF] added listening port 6300 (six-thousand)
2022/05/05 10:48:45 [BPF] added listening port 6400 (six-thousand)
2022/05/05 10:48:45 [BPF] added listening port 6500 (six-thousand)
2022/05/05 10:48:45 [BPF] added listening port 7001 (seven-thousand)
2022/05/05 10:48:45 [BPF] added listening port 7200 (seven-thousand)
2022/05/05 10:48:45 [BPF] added listening port 7300 (seven-thousand)
2022/05/05 10:48:45 [BPF] added listening port 7400 (seven-thousand)
2022/05/05 10:48:49 [CONNECTED] target=tcp-echo.fly.dev:6001

^C2022/05/05 10:54:00 signal received
2022/05/05 10:54:00 [CLOSING] socket/port maps
2022/05/05 10:54:00 [CLOSING] nsnet link
2022/05/05 10:54:00 [CLOSING]listener on port 8080
2022/05/05 10:54:00 server stopped.

$ ls /sys/fs/bpf -1
proxy_dispatch_prog
proxy_ports
proxy_socket

$ bpftool prog show
40: sk_lookup  name echo_dispatch  tag da043673afd29081  gpl
        loaded_at 2022-05-05T10:12:09+0000  uid 0
        xlated 272B  jited 155B  memlock 4096B  map_ids 27,28
        
$ bpftool map dump id 27
Found 0 elements

$ bpftool map dump id 28
key: 00 00 00 00  value: <no entry>
Found 0 elements
```


## How do you update the maps when configuration changes?


The real magic is in this method.

```go
// ReloadConfig reads from the ConfigStore and update the BPF Port Map
func (p *Proxy) ReloadConfig() error {
  log.Println("[RELOAD] config...")

  cfg, err := p.ConfigStore.Read()
  if err != nil {
    return err
  }

  // get the old port set for cleaning up
  oldPorts := GetConfigPorts(p.cfg)
  p.cfg = cfg

  newPorts := make([]int, 0)
  for _, app := range p.cfg.Apps {
    p.appTargetPool[app.Name] = target.NewPool(app.Targets...)

    for _, port := range app.Ports {
      p.appPortMap[port] = app.Name

      if err := p.portMap.EnsureUpdate(port); err != nil {
        log.Printf("[BPF] failed to add port %d to port map\n", port)
      } else {
        log.Printf("[BPF] added listening port %d (%s)\n", port, app.Name)
      }

      newPorts = append(newPorts, port)
    }
  }

  deletedPorts := GetDeletedPorts(oldPorts, newPorts)
  for _, port := range deletedPorts {
    if err := p.portMap.Delete(port); err != nil {
      log.Printf("[BPF] failed to delete port %d from port map\n", port)
    }
  }

  return nil
}
```


It gets triggered whenever the `ConfigWatcher` channel receives a notification which results on we doing a `Read` in the `ConfigStore` to retrieve a fresh `config.Config` instance. After that, we proceed to retrieve the cached configuration to figure out if there any ports that we need to cleanup (like when we removed port `6001` ). The cached configuration is being store in a property called `cfg` inside the proxy internal `struct` and we make a list of the ports in the cache compared with the one in the new configuration state to evaluate soon to be deleted ports in the BPF map.

For simplicity, I decided to create two structures called `SockMap` and `PortMap` which wrap the `ebfp.Map` methods for `Lookup` , `Update` and `Delete` without having to worry about their key/value types or anything else. The source of these structures can be found inside the `internal/proxy/v2` package.

This is an example of the `PortMap` that is being used in the `ReloadConfig` callback.

```go
package v2

import (
  "github.com/cilium/ebpf"
)

type PortMap struct {
  Path   string
  bpfMap *ebpf.Map
}

func NewPortMap(pinnedPath string) *PortMap {
  return &PortMap{Path: pinnedPath}
}

func (s *PortMap) Load() error {
  bpfMap, err := LoadPinnedMap(s.Path)
  if err != nil {
    return err
  }
  s.bpfMap = bpfMap
  return nil
}

func (s *PortMap) Close() error {
  return s.bpfMap.Close()
}

func (s *PortMap) EnsureUpdate(port int) error {
  return s.bpfMap.Update(uint16(port), uint8(0), ebpf.UpdateAny)
}

func (p *PortMap) Lookup(port int) error {
  var value string
  return p.bpfMap.Lookup(uint16(port), &value)
}

func (p *PortMap) Delete(port int) error {
  return p.bpfMap.Delete(uint16(port))
}
```

This is pretty much it. Thank you very much for your patience. It was fun!
