# Making a model for a project

A model file describes, in simple shapes, what a project is about. `ctx` turns it
slowly beside the terminal, lights the parts whose files were just saved, and
moves the parts that belong to what is running.

Look at the project first: its README, its folders, what it is for. Then build one
clear scene that nobody could mistake for another project: the thing itself, not a
logo and not a chart. Give each important folder a part of its own with `watch=`.

Save it where `ctx model` says and look at it, from more than one side:

    ctx render --png out.png --while serving,busy .
    ctx render --png back.png --turn 200 .

An open sidebar shows a changed file within a few seconds.

## The file

One shape per line. `#` starts a comment. Lines that are indented under a `group`
belong to it. x runs to the right, y up and z to the viewer; the floor is y = 0. A
scene is about 3 wide; `ctx` brings any size to fit. `tilt` is how far you look down on
it. A scene with a dull back, such as a screen, does not turn all the way round with
`sway 60`: it turns 60 degrees to each side.

    name  A lighthouse for small boats
    tilt  0.42
    sway  0
    color stone #d8d4c8 gloss=.2
    color red   #d8323c gloss=.5
    color lamp  #ffe08a glow=1

    cyl 0 0 0  1.2 .3  stone bevel=.05
    group watch=src
      cyl 0 .3 0  .42 1.6  red to=.3
      box 0 .3 .38  .2 .4 .08  stone bevel=.02
    group at=0,2.05,0 spin=.2 on=serving watch=server
      ball 0 0 0 .16 lamp
      box .3 -.04 0  .5 .08 .08  lamp
    tube .03 stone  -1,.3,0  -.6,.7,.2  0,.5,.6

| Shape | Numbers, then the colour |
|---|---|
| `box x y z  w h d` | stands on the middle of its underside; `bevel=` rounds the edges |
| `cyl x y z  r h` | `to=` another radius at the top (0 for a cone), `sides=`, `bevel=` |
| `ball x y z  r` | around its middle; `size=x,y,z` for one that is not round |
| `ring x y z  R r` | lies flat; `turn=90,0,0` stands it up |
| `lathe x y z` | then `radius,height` points: an outline turned round, such as a vase |
| `slab x y z  h` | then `x,z` points: a flat outline, raised to a height |
| `tube r` | colour, then `x,y,z` points: a smooth line; `straight` for corners |
| `text x y z  size depth` | colour, then `"WORDS"` in capitals, looking to the front |
| `pic x y z  w h` | `file=docs/logo.png`: a picture of the project's own, png or jpg |
| `voxels x y z  size` | blocks, see below |

A colour is a name from `color` or `#rrggbb`. `gloss=` and `glow=` run from 0 to 1,
`pixel` gives a blocky grain, and `top=` another colour to upper sides.

On any shape or group:

| | |
|---|---|
| `at=x,y,z` `turn=x,y,z` `scale=` | place, degrees and size |
| `repeat=4:.5,0,0` | that many, each a step further |
| `round=6` | that many around the y axis |
| `watch=src,docs` | glows after a file in there was saved |
| `grow=src` | is as tall as that folder is large, next to other `grow=` parts |
| `count=docs` | with `repeat=`: one for every file, up to that many |
| `spin=.5` or `spin=x:.5` | turns per second |
| `bob=y:.1:.5` | moves by .1, .5 times a second |
| `swing=z:20:.5` | swings by 20 degrees |
| `on=busy` | moves only then |
| `show=serving` | is only there then |

`on` and `show` take `serving` (something runs from the project), `busy` (an agent
works), `waiting` (an agent waits for an answer), `agent` (one is there) and
`quiet` (nothing runs).

Blocks are drawn as layers, the lowest first, with `-` between them. The first row
is the back. A space or `.` is empty.

    key G=#63b341 S=#82868d
    voxels 0 0 0 .2
    |SSS|
    |SSS|
    -
    |G..|
    |GG.|

## What looks good

- One main thing that fills the picture, and a few small ones that tell the rest.
- Few colours: dark or neutral surfaces, and one or two strong ones.
- `bevel` of about a tenth of the smallest side on anything made by hand.
- `glow` only on what gives light. White surfaces look better a little grey.
- Something that moves slowly, and something that only shows while it is `serving`
  or `busy`.
- At most 60,000 triangles; most scenes need fewer than 5,000.
