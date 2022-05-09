# Fly Challenge Notes

# Setup: Fly

As a way to get more familiar with the Fly platform, I used the dev volume recommended in `BPF.md`.

1. My development process included connecting via `ssh -A` enabling key forwarding to facilitate downloading the private repository from GitHub.
2. Install some packages to make my development life easier eg. `apt update && apt install vim tmux iproute2 ncat -y`
3. Pull the GitHub private repository `git pull git:// ... `
4. Open a tmux session to work with multiple panes `tmux new -s fly-challenge`

There is a small `bash` script that deals with the setup of the fly volumne. in `fly-setup.sh`.

# Part 1: TCP Proxy

> Along with your code, include a `NOTES.md`that goes over:

> - a short summary of what you built
> - how you add hot config reloading that doesn't break existing connections
> - what might break if your proxy were under heavy load
> - what, if anything, you'd improve if you had more time

### Summary

A simple tcp proxy that reads a `config.json` and creates one `net.Listener` per _port_ associated with an _application_. 

Each app has a set of _targets_ that are used as a source for a synchronized round-robin pool package in `internal/target/pool.go` that is initialized when we create the port listener. This allows each port listener to share the target pool associated with the application.

```go
for _, app := range p.cfg.Apps {
    // Make a new synchronized target pool for this app that will be shared by all it's port listeners.
    pool := target.NewPool(app.Targets...)

    for _, port := range app.Ports {
        // Create a new net.TCPListener and inject the target pool associated with the app
        go p.startAppListener(ctx, app.Name, port, pool)
    }
}
```

Every time we receive a connection from a client, we try to connect to a target by doing multiple attempts with a `net.Dial` until we find a healthy one. The number of attempts is set to the total number of targets associated with the app configuration. 

The code for this version of proxy lives in `internal/proxy` and the round-robin target pool is found in `internal/target`.

NOTE: Please bear in mind, this `v1` proxy was the first attempt and does not support hot config reloading. However, the `v2` that is explained in the second part of this document has a working implementation of it, a “cleaner" code base and the `bpf` implementation for socket steering.

### On Hot Config Reloading

A simple way to implement hot config reloading is storing a listener _registry_ with references to the `net.TCPListener` for every port as well as additional metadata. 

Once we detect a config reload via the channel from `pkg/config` we update the registry by either adding an entry or invalidating an existing one so it cannot receive new connections while not breaking the ones that are already in process. Once a port listener is removed from the config and we have invalidated it via a property or flag, we can refuse new connections from clients attempting to connect to that port and schedule the closing of that listener after a reasonable amount of time or after we ensure that there are no longer any existing connections being served by that port.

> Please refer to Part 2 for an actual implementation of hot config reloads with live updates to eBPF maps.

The `internal/proxy/v2` code supports adding, removing ports to existing apps and even creating new apps with new ports. 

For example, adding a new app entry with new ports and targets to the existing config should work just fine.

```json
{
  "Name": "foobar",
  "Ports": [
    9000
  ],
  "Targets": [
    "tcp-echo.fly.dev:5001",
    "tcp-echo.fly.dev:5002"
  ]
}
```

```bash
$ go run cmd/proxyv2/main.go &

$ nc localhost 9000
```

### Breaking Scenarios

- Some editors (i.e. Vim) cause different sequence of `fsnotify` events that might render the watcher useless. That's the reason I used mostly `nano` for testing hot config reloading
- The hot config reloading is not implemented in `v1` but one using BPF maps reloads is in `v2`
- The server does not handle configs with the same ports used by multiple applications
- It was a big pain to get the socket fd from a listener, at the end of the day `net.SyscallConn` saved the day with the `RawConn.Control`
- The connection to the target is not actively closed by the proxy

### Improvements

- Clean and organize the code better, it was done in a rush
- Identify potential bottlenecks that might impact throughput and general performance (io/mem) through profiling and fuzzying
- Metrics and observability on # of connections, errors, bytes transferred, etc
- [BPF] Support multiple sockets instead of just one in `proxy_socket`
- [BPF] Load the BPF program from `cilium/ebpf` and remove the need for `bpftool`

# Part 2: BPF Steering

> Update the `NOTES.md` file from Part 1 to cover:

> - what you did to add BPF steering
> - how you'd update the BPF maps when configuration changes

## How did you add BPF steering to the proxy?

The first thing I did was follow step by step the slides and code from the ebpf summit 2020 presentation by Jakub Sitnicki. Then ported most of the code from C to Cilium `ebpf` go library with the sole exception of the program loading which still uses `bpftool`. Did not devote time for `bpf2go`.

The C program is basically a ripoff from Jakub’s original, only replacing the `echo` references to `proxy`. So this means the BPF maps and BPF program is virtually the same.

All the BPF artifacts (program, maps and link) are being pinned under `/sys/fs/bpf` as followed:

- BPF Program `/sys/fs/bpf/proxy_dispatch_prog`
- Network Namespace Link `/sys/fs/bpf/proxy_dispatch_link`
- BPF Port Map `/sys/fs/bpf/proxy_ports`
- BPF Socket Map `/sys/fs/bpf/proxy_socket`

The general approach is:

1. Compile the BPF program
2. Load and pinn the program and maps through `bpftool`
3. Run the `cmd/proxyv2/main.go` service
4. Verify the BPF port map is updated with the proxy configurations and the socket fd associated with the BPF socket map
5. Test the services

The proxy server cli is stored under the `cmd/proxyv2/main.go` file while the source code can be found in `internal/proxy/v2`. It reuses the Target Pool from `internal/target` and the `pkg/config` package.

## How to run it?

1. ### **First, let’s build the C program and load it to the Kernel.**

Assuming we have all the dependencies, this can be done by just running `make`. This performs the compilation, prog/maps load, pinning and cleaning of the binary.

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

You can now see that the program and the BPF maps are pinned in `/sys/fs/bpf`.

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


Now this is the interesting part, the proxy server updated the BPF maps with the ports configured in the `config.json`. 
Let's take a look at the contents of the `proxy_ports` and `proxy_socket` maps after starting the server.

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


The most interesting app is `six-thousand` since it has a bad target that needs to be handled and will allow us to test the target load balancing and connection resilience for a better user experience.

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
6. Attempt to connect to port `6001` and expect to be refused

You know what, let’s make a 2-min video of this instead → [https://www.dropbox.com/s/r5xc83ri54ipffk/testing-proxy.mov?dl=0](https://www.dropbox.com/s/r5xc83ri54ipffk/testing-proxy.mov?dl=0)

Bear in mind that you can add more apps with ports and their targets.

5. ### Cleaning things up


To close the proxy server do `CTRL-C` and you will see a message like the one below. The service automatically cleans the port entries in `proxy_ports` and the socket identifier in `proxy_socket` as well as removing the `netns` link.

This allows us to start and stop the server as much as we want.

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

func (s *PortMap) Lookup(port int) error {
  var value string
  return s.bpfMap.Lookup(uint16(port), &value)
}

func (s *PortMap) Delete(port int) error {
  return s.bpfMap.Delete(uint16(port))
}
```

This is pretty much it. 

Thank you very much for your patience. It was fun!
