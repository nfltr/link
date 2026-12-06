#!/usr/bin/perl
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# read-squash.pl FILE: one session's read trace (LINKTRACE_READ,
# spec/TraceSessionRead.tla) with its byte counts in runs instead of
# bytes, to stdout. SessionRead.tla gives each byte an id: a trace of a
# few MB made TLC build functions of a million entries at every step, and
# no check finished in 300 s (LINKTRACE2).
#
# A run is a stretch of bytes no step splits: the trace is replayed (the
# queue's slices, s.rest, each WriteTo's tail) and every place a step
# starts or ends a stretch cuts: a slice's start, its end when a Pop takes
# it, the end of a Copy. Each byte count becomes the number of runs that
# start in it (an Append inside a run: none, a Grow of 0). A run counts as
# sent with its first byte; it is taken only whole, from a slice whose
# bytes all came. The bytes of one run move together at every step, so the model's steps and
# invariants (Once, InOrder, NoLoss, ReleaseOnce, NoUseAfterRelease,
# NoForgedEOF) hold of the squashed trace exactly when they hold of the
# trace (spec/README.md "Session reads"). A trace whose counts do not
# replay (a Begin, Pop, WTake or WWrite whose n is not what the replay
# holds, a Copy past s.rest, a Push past the queue's end) is printed
# unchanged: TLC checks it byte by byte, and rejects it.
use strict;
use warnings;

my @lines;
while (<>) {
	chomp;
	next if $_ eq '';
	my %f;
	$f{$1} = $3 while /"(\w+)":("?)([^,"}]*)\2/g;
	push @lines, [ $_, \%f ];
}
my %copier;
for (@lines) {
	my $f = $_->[1];
	$copier{ $f->{r} } = 1 if $f->{ev} =~ /^(WTake|WRefuse|WEnd|Pump|PumpRefuse)$/;
}

# Positions: byte b's start is b, the byte after the last sent is next.
my ( $next, @q, @rest, %tail, %cut, @len ) = (1);
$cut{1} = 1;
my $bad;
sub need { $bad = 1 unless $_[0] }
for my $i ( 0 .. $#lines ) {
	my $f  = $lines[$i][1];
	my $ev = $f->{ev};
	my $n  = $f->{n} // 0;
	if ( $ev eq 'Push' ) {
		push @q, [ $next, $next + $n ];
		$next += $n;
		need( $f->{b} == $next - 1 );
	} elsif ( $ev eq 'Append' ) {
		need( @q > 0 );
		last if $bad;
		$q[-1][1] += $n;
		$next     += $n;
		need( $f->{b} == $next - 1 );
	} elsif ( $ev eq 'Begin' ) {
		need( !@rest && $n == 0 || @rest && $rest[1] - $rest[0] == $n );
		$len[$i] = [ @rest ? @rest : ( 0, 0 ) ];
	} elsif ( $ev eq 'Pop' && $copier{ $f->{r} } ) {
		my $k = $f->{k};
		need( $k <= @q );
		last if $bad;
		my @t = $k ? ( $q[0][0], $q[ $k - 1 ][1] ) : ( 0, 0 );
		splice @q, 0, $k;
		$cut{ $t[1] } = 1 if $k;
		$tail{ $f->{r} } = [@t];
		need( $t[1] - $t[0] == $n );
		$len[$i] = [@t];
	} elsif ( $ev eq 'Pop' ) {
		if ( ( $f->{res} // '' ) eq 'data' ) {
			need( @q > 0 );
			last if $bad;
			@rest = @{ shift @q };
			$cut{ $rest[1] } = 1;
			need( $rest[1] - $rest[0] == $n );
			$len[$i] = [@rest];
		}
	} elsif ( $ev eq 'Copy' ) {
		if (@rest) {
			need( $n <= $rest[1] - $rest[0] );
			last if $bad;
			$len[$i] = [ $rest[0], $rest[0] + $n ];
			$rest[0] += $n;
			$cut{ $rest[0] } = 1;
			@rest = () if $rest[0] == $rest[1];
		} else {
			need( $n == 0 );
		}
	} elsif ( $ev eq 'WTake' ) {
		my @t = @rest ? @rest : ( 0, 0 );
		need( $t[1] - $t[0] == $n );
		$tail{ $f->{r} } = [@t];
		@rest = ();
		$len[$i] = [@t];
	} elsif ( $ev eq 'WWrite' ) {
		my @t = @{ $tail{ $f->{r} } // [ 0, 0 ] };
		need( $t[1] - $t[0] == $n );
		$len[$i] = [@t];
		$tail{ $f->{r} } = [ 0, 0 ];
	}
	last if $bad;
	$cut{ $next - $n } = 1 if $ev eq 'Push';
}
if ($bad) {
	print "$_->[0]\n" for @lines;
	exit 0;
}
# rank(p): the runs that start before position p.
my @cuts = sort { $a <=> $b } keys %cut;
sub rank {
	my ( $p, $lo, $hi ) = ( $_[0], 0, scalar @cuts );
	while ( $lo < $hi ) {
		my $m = int( ( $lo + $hi ) / 2 );
		if   ( $cuts[$m] < $p ) { $lo = $m + 1 }
		else                    { $hi = $m }
	}
	return $lo;
}
my $runs = sub { rank( $_[1] ) - rank( $_[0] ) };
for my $i ( 0 .. $#lines ) {
	my ( $l, $f ) = @{ $lines[$i] };
	my $ev = $f->{ev};
	my $n;
	if ( $ev eq 'Push' || $ev eq 'Append' ) {
		my $end = $f->{b} + 1;
		$n = $runs->( $end - $f->{n}, $end );
		my $b = rank($end);
		$l =~ s/"b":\d+/"b":$b/;
	} elsif ( $len[$i] ) {
		$n = $runs->( @{ $len[$i] } );
	}
	$l =~ s/"n":\d+/"n":$n/ if defined $n;
	print "$l\n";
}
