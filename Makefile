setup:
	# Compile C code to ELF that will be loaded via bpftool
	clang -O2 -target bpf -I/usr/local/include -c tools/proxy_dispatch.bpf.c -o tools/proxy_dispatch.o

	# Load BPF program and pin it
	bpftool prog load tools/proxy_dispatch.o /sys/fs/bpf/proxy_dispatch_prog
	bpftool prog show pinned /sys/fs/bpf/proxy_dispatch_prog
	
	# Pin BPF maps to /sys/fs/bpf{ proxy_ports, proxy_socket }
	/usr/local/go/bin/go run cmd/pinmaps/main.go

	# Clean binary
	rm tools/proxy_dispatch.o

clean:
	rm /sys/fs/bpf/proxy_dispatch_prog
	rm /sys/fs/bpf/proxy_ports
	rm /sys/fs/bpf/proxy_socket
