// The operand a choice takes decides what a value that cannot be read is: a structured
// value there is reported, plain data there is passed over like any other.
package test {
    private import ScalarValues::*;

    attribute def Sample {
        attribute number : Integer;
        assert constraint positive { number > 0 }
    }

    calc def MakeSample { in n : Integer; return : Sample = new Sample(n); }
    calc def Hand { in x; return r; }
    calc def Pass :> Hand { return r = x; }

    calc def Either { in n : Integer; return r = new Sample(n) ?? 1; }
    part def Holder { calc again { return : Holder; } }
    part holder : Holder;

    part example {
        attribute scale : Integer = 3;
        attribute unset : Integer;
        attribute failing = if scale > 0 ? new Sample(unset + 1) else 1..5;
        attribute unused = if scale < 0 ? new Sample(unset + 1) else unset + 1;
        attribute lead = (unset + 1) ?? new Sample(1);
        attribute handed = Pass(new Sample(-1));
        attribute flag : Boolean = true;
        attribute selected = if flag ? new Sample(-3) else 1;
        attribute made = if flag ? MakeSample(unset + 1) else 1;
        attribute absent : Sample[0..1];
        attribute none[*] = (if flag ? absent else 1, unset + 1);
        attribute nothing[*] = (absent ?? null, unset + 1);
        attribute searched[*] = (if flag ? 1 else holder.again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again().again(),
            if flag ? new Sample(unset + 1) else 1);
        attribute either = Either(unset + 1);
        attribute deep[*] = ((if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? (if flag ? new Sample(1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1) else 1),
            if flag ? new Sample(unset + 1) else 1);
        attribute shared0 = new Sample(2);
        attribute shared1 = if flag ? shared0 else shared0;
        attribute shared2 = if flag ? shared1 else shared1;
        attribute shared3 = if flag ? shared2 else shared2;
        attribute shared4 = if flag ? shared3 else shared3;
        attribute shared5 = if flag ? shared4 else shared4;
        attribute shared6 = if flag ? shared5 else shared5;
        attribute shared7 = if flag ? shared6 else shared6;
        attribute shared8 = if flag ? shared7 else shared7;
        attribute shared9 = if flag ? shared8 else shared8;
        attribute shared10 = if flag ? shared9 else shared9;
        attribute shared11 = if flag ? shared10 else shared10;
        attribute shared12 = if flag ? shared11 else shared11;
        attribute shared13 = if flag ? shared12 else shared12;
        attribute shared14 = if flag ? shared13 else shared13;
        attribute shared15 = if flag ? shared14 else shared14;
        attribute shared16 = if flag ? shared15 else shared15;
        attribute shared17 = if flag ? shared16 else shared16;
        attribute shared18 = if flag ? shared17 else shared17;
        attribute shared19 = if flag ? shared18 else shared18;
        attribute shared20 = if flag ? shared19 else shared19;
        attribute shared21 = if flag ? shared20 else shared20;
        attribute shared22 = if flag ? shared21 else shared21;
        attribute shared23 = if flag ? shared22 else shared22;
        attribute shared24 = if flag ? shared23 else shared23;
        attribute shared25 = if flag ? shared24 else shared24;
        attribute shared26 = if flag ? shared25 else shared25;
        attribute shared27 = if flag ? shared26 else shared26;
        attribute shared28 = if flag ? shared27 else shared27;
        attribute shared29 = if flag ? shared28 else shared28;
        attribute shared30 = if flag ? shared29 else shared29;
        attribute shared31 = if flag ? shared30 else shared30;
        attribute shared32 = if flag ? shared31 else shared31;
        attribute shared33 = if flag ? shared32 else shared32;
        attribute shared34 = if flag ? shared33 else shared33;
        attribute shared35 = if flag ? shared34 else shared34;
        attribute shared36 = if flag ? shared35 else shared35;
        attribute shared37 = if flag ? shared36 else shared36;
        attribute shared38 = if flag ? shared37 else shared37;
        attribute shared39 = if flag ? shared38 else shared38;
        attribute shared40 = if flag ? shared39 else shared39;
        attribute shared41 = if flag ? shared40 else shared40;
        attribute shared42 = if flag ? shared41 else shared41;
        attribute shared43 = if flag ? shared42 else shared42;
        attribute shared44 = if flag ? shared43 else shared43;
        attribute shared45 = if flag ? shared44 else shared44;
        attribute shared46 = if flag ? shared45 else shared45;
        attribute shared47 = if flag ? shared46 else shared46;
    }
}
