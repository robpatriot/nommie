# The address Caddy reports (production host)

On the host, with a swarm initialised there and two free ports agreed:

```sh
HOST_PORT=<port A> INGRESS_PORT=<port B> docker stack deploy --detach=false -c stack.yaml address
```

From another machine, on the host's network and, through a forwarded
port, from the internet:

```sh
curl http://<host>:<port A>/    # host mode: the caller's own address expected
curl http://<host>:<port B>/    # ingress: expected to be an address of the ingress network
```

Remove it with `docker stack rm address`, which removes its config too.
