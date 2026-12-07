#!/bin/sh
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0

# jobcpus.sh: the CPUs this job is given, the least of: the online CPUs, the
# ones it may run on (nproc: affinity, cpuset), its cgroup's cpu.max quota
# (rounded up) and GOMAXPROCS (a CI runner's share of a VM shared by its
# slots). A VM's CPU count alone ran 16 TLCs in a 3-CPU slot: a check sat at
# 0 states/min past its timeout. JOBCPUS_CGROUP: the cgroup directory.
n=$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 2)
a=$(nproc 2>/dev/null) && [ "$a" -lt "$n" ] && n=$a
g=${JOBCPUS_CGROUP:-/sys/fs/cgroup$(sed -n 's/^0:://p' /proc/self/cgroup 2>/dev/null)}
if { read -r q p <"$g/cpu.max"; } 2>/dev/null && [ "$q" != max ] && [ "${p:-0}" -gt 0 ]; then
	q=$(((q + p - 1) / p))
	[ "$q" -lt "$n" ] && n=$q
fi
case ${GOMAXPROCS:-} in '' | *[!0-9]*) ;; *) [ "$GOMAXPROCS" -lt "$n" ] && n=$GOMAXPROCS ;; esac
[ "$n" -ge 1 ] 2>/dev/null || n=1
echo "$n"
