# Telescope Mass Report

Mass rollup for the telescope assembly. Masses are in kg \| not \#grams, \*not\* \_lbs\_, \`raw\`, \<b>\&plain\</b>.

Reading order: *em\*ph\*asis* **bold\_move** `` mass >= `limit` `` [the \[spec\]](<https://example.com/spec(v2).md>) [Subsystem Masses \| by \*name\*](#breakdown) [the zone groups](#zones)

<a id="zones"></a>

*Subsystems grouped by zone*

**zone: support \| \*frame\***

| zone | name | mass |
| --- | --- | --- |
| support \| \*frame\* | baffle\|shroud \*tricky\* | 1.5 |
| support \| \*frame\* | mount | 15 |

**zone: payload**

| zone | name | mass |
| --- | --- | --- |
| payload | optics | 8.5 |
| payload | segmentControl | 20 |

<a id="breakdown"></a>

## Subsystem Masses \| by \*name\*

*All subsystems by mass*

| name | mass |
| --- | --- |
| baffle\|shroud \*tricky\* | 1.5 |
| mount | 15 |
| optics | 8.5 |
| segmentControl | 20 |

*Mass margins (allocated - estimated)*

| name | label | margin |
| --- | --- | --- |
| baffle\|shroud \*tricky\* | subsystem: baffle\|shroud \*tricky\* | -1.5 |
| mount | subsystem: mount | 0 |
| optics | subsystem: optics | 1.5 |
| segmentControl | subsystem: segmentControl | 5.5 |

*Subsystem notes*

| shortName | name | documentation |
| --- | --- | --- |
|  | baffle\|shroud \*tricky\* |  |
| M3\|\* | mount |  |
| M1 | optics | The primary mirror assembly., Collects light \| not \*heat\*<br>from the target. |
|  | segmentControl | Actuators that phase the mirror segments. |

**M3\|\***

**M1** — The primary mirror assembly. Collects light \| not \*heat\* from the target.

Actuators that phase the mirror segments.

### Heavy Subsystems

mount segmentControl

1. mount
2. segmentControl

**mount** [mount](<https://example.com/parts#mount>) **segmentControl** [segmentControl](<https://example.com/parts#segmentControl>)

- `mount`
- `segmentControl`

### Missing Subsystems

| name | mass |
| --- | --- |

## Diagrams

*Imaging chain interconnection*

```dot
// view: Observatory::interconnectView
// kind: interconnection
// stated: render asInterconnectionDiagram
// layout: dot
digraph "Observatory::interconnectView" {
  graph [fontname="Liberation Sans", fontcolor="#142740", bgcolor="#F5F8FC"];
  node [shape=box, style=filled, fillcolor=white, color="#5B789D", fontname="Liberation Sans", fontsize=12, fontcolor="#142740", penwidth=1];
  edge [color="#5B789D", fontname="Liberation Sans", fontsize=10, fontcolor="#142740", penwidth=1];
  subgraph "cluster_frame" {
    label=<<font point-size="10"><i>«view»</i></font> <b>Observatory::interconnectView</b>>;
    labeljust=l;
    labelloc=t;
    penwidth=0.5;
    margin=8;
    subgraph "cluster_n0" {
      label=<<table border="0" cellborder="0" cellspacing="0" cellpadding="2"><tr><td align="center" border="2" sides="L" color="#0072B2" bgcolor="#D1E6F1"><font point-size="10"><i>«part»</i></font><br/><b>imagingChain</b></td></tr></table>>;
      labeljust=c;
      labelloc=t;
      color="#5B789D";
      penwidth=1;
      style="rounded,filled";
      fillcolor=white;
      "n0" [shape=point, style=invis, width=0, height=0, label=""];
      "n1" [shape=plain, style=solid, label=<<table border="0" cellborder="0" cellspacing="0" cellpadding="0"><tr><td colspan="4"><table border="1" cellborder="0" cellspacing="0" cellpadding="6" bgcolor="white" style="rounded"><tr><td><table border="0" cellborder="0" cellspacing="0" cellpadding="2"><tr><td align="center" border="2" sides="L" color="#0072B2" bgcolor="#D1E6F1"><font point-size="10"><i>«part»</i></font><br/><b>camera</b></td></tr></table></td></tr></table></td></tr><tr><td width="6"></td><td port="n1.0" border="1" fixedsize="true" width="10" height="10" bgcolor="#D1EEE6"></td><td align="left"><font point-size="8">^output</font></td><td width="6"></td></tr></table>>];
      "n2" [shape=plain, style=solid, label=<<table border="0" cellborder="0" cellspacing="0" cellpadding="0"><tr><td width="6"></td><td port="n2.0" border="1" fixedsize="true" width="10" height="10" bgcolor="#D1EEE6"></td><td align="left"><font point-size="8">^input</font></td><td width="6"></td></tr><tr><td colspan="4"><table border="1" cellborder="0" cellspacing="0" cellpadding="6" bgcolor="white" style="rounded"><tr><td><table border="0" cellborder="0" cellspacing="0" cellpadding="2"><tr><td align="center" border="2" sides="L" color="#0072B2" bgcolor="#D1E6F1"><font point-size="10"><i>«part»</i></font><br/><b>recorder</b></td></tr></table></td></tr></table></td></tr></table>>];
    }
    { rank=min; "frame_tr" [shape=none, margin=0, label=<<font point-size="10">expose imagingChain</font>>]; }
  }
  "n1":"n1.0" -> "n2":"n2.0" [arrowhead=none, penwidth=3, color="#0C5855"];
}
```

*Observatory states, left to right*

```dot
// kind: state
// stated: the diagram states kind "state"
// layout: dot
digraph {
  graph [fontname="Liberation Sans", fontcolor="#142740", rankdir=LR, bgcolor="#F5F8FC"];
  node [shape=box, style=filled, fillcolor=white, color="#5B789D", fontname="Liberation Sans", fontsize=12, fontcolor="#142740", penwidth=1];
  edge [color="#5B789D", fontname="Liberation Sans", fontsize=10, fontcolor="#142740", penwidth=1];
  subgraph "cluster_n0" {
    label=<<table border="0" cellborder="0" cellspacing="0" cellpadding="2"><tr><td align="center" border="2" sides="L" color="#E69F00" bgcolor="#FBEED1"><font point-size="10"><i>«state»</i></font><br/><b>operatingStates</b></td></tr><hr/><tr><td><font point-size="10">state transition</font></td></tr></table>>;
    labeljust=c;
    labelloc=t;
    color="#5B789D";
    penwidth=1;
    style="rounded,filled";
    fillcolor=white;
    "n0" [shape=point, style=invis, width=0, height=0, label=""];
    "n3" [shape=point, fillcolor=black, label=""];
    "n1" [style="rounded,filled", label=<<table border="0" cellborder="0" cellspacing="0" cellpadding="2"><tr><td align="center" border="2" sides="L" color="#E69F00" bgcolor="#FBEED1"><font point-size="10"><i>«state»</i></font><br/><b>^idle</b></td></tr><hr/><tr><td align="left">initial</td></tr></table>>];
    "n2" [style="rounded,filled", label=<<table border="0" cellborder="0" cellspacing="0" cellpadding="2"><tr><td align="center" border="2" sides="L" color="#E69F00" bgcolor="#FBEED1"><font point-size="10"><i>«state»</i></font><br/><b>^observing</b></td></tr></table>>];
  }
  "n3" -> "n1" [arrowhead=vee, color="#6A5826"];
  "n1" -> "n2" [arrowhead=vee, color="#6A5826"];
  "n2" -> "n1" [arrowhead=vee, color="#6A5826"];
}
```

## Declared Types

The declared type of the telescope, by relationship traversal.

*Type of telescope*

| element |
| --- |
| Assembly \*frame\* |

- Assembly \*frame\*
