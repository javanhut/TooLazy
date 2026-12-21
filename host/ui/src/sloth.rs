//! Drawing the sloth.
use crate::shade;
use objc2::rc::Retained;
use objc2::runtime::AnyObject;
use objc2_app_kit::{
    NSAffineTransformNSAppKitAdditions, NSBezierPath, NSColor, NSFont, NSFontAttributeName, NSFontWeightHeavy,
    NSForegroundColorAttributeName, NSGraphicsContext, NSLineCapStyle, NSStringDrawing,
};
use objc2_foundation::{NSAffineTransform, NSDictionary, NSPoint, NSRect, NSSize, NSString};

pub const ASLEEP: i32 = 0;
pub const LISTENING: i32 = 1;
pub const THINKING: i32 = 2;
pub const ACTING: i32 = 3;
pub const ASKING: i32 = 4;
pub const SPEAKING: i32 = 5;
pub const PAUSED: i32 = 6;

pub fn mood_name(mood: i32) -> &'static str {
    match mood {
        LISTENING => "listening",
        SPEAKING => "speaking",
        THINKING => "thinking",
        ACTING => "using your Mac",
        ASKING => "waiting for your approval",
        PAUSED => "paused",
        _ => "asleep",
    }
}

fn mood_color(mood: i32) -> Retained<NSColor> {
    shade(match mood {
        LISTENING => 0x1FA893,
        SPEAKING => 0x3F8CE0,
        THINKING => 0x8A63D2,
        ACTING => 0xF08A24,
        ASKING => 0xE5484D,
        _ => 0x8C8C8C,
    })
}

type Spot = (f64, f64);

pub fn oval(x: f64, y: f64, w: f64, h: f64, color: &NSColor) {
    color.setFill();
    NSBezierPath::bezierPathWithOvalInRect(NSRect::new(NSPoint::new(x - w / 2., y - h / 2.), NSSize::new(w, h))).fill();
}

pub fn curve(from: Spot, one: Spot, two: Spot, to: Spot, width: f64, color: &NSColor) {
    let point = |(x, y)| NSPoint::new(x, y);
    let path = NSBezierPath::bezierPath();
    path.moveToPoint(point(from));
    path.curveToPoint_controlPoint1_controlPoint2(point(to), point(one), point(two));
    path.setLineWidth(width);
    path.setLineCapStyle(NSLineCapStyle::Round);
    color.setStroke();
    path.stroke();
}

fn rounded(x: f64, y: f64, w: f64, h: f64, radius: f64) {
    let area = NSRect::new(NSPoint::new(x, y), NSSize::new(w, h));
    NSBezierPath::bezierPathWithRoundedRect_xRadius_yRadius(area, radius, radius).fill();
}

fn letter(text: &str, x: f64, y: f64, size: f64, color: &NSColor) {
    let font = NSFont::systemFontOfSize_weight(size, unsafe { NSFontWeightHeavy });
    unsafe {
        let look = NSDictionary::<NSString, AnyObject>::from_slices(
            &[NSFontAttributeName, NSForegroundColorAttributeName],
            &[&*font as &AnyObject, color],
        );
        NSString::from_str(text).drawAtPoint_withAttributes(NSPoint::new(x, y), Some(&look));
    }
}

/// Draws in a space of its own: moved to a place, and turned by degrees.
pub fn turned(x: f64, y: f64, degrees: f64, draw: impl FnOnce()) {
    NSGraphicsContext::saveGraphicsState_class();
    let place = NSAffineTransform::transform();
    place.translateXBy_yBy(x, y);
    place.rotateByDegrees(degrees);
    place.concat();
    draw();
    NSGraphicsContext::restoreGraphicsState_class();
}

fn arm(side: f64, lift: f64, fur: &NSColor, claw: &NSColor) {
    let (top, x) = (13. + lift, 48. + side * 27.);
    curve((48. + side * 21., 58.), (48. + side * 38., 46.), (x + side * 4., 28.), (x, top), 10., fur);
    for index in -1..=1 {
        let at = x + index as f64 * 3.4;
        curve((at, top - 3.), (at, top - 9.), (at - side, top - 9.), (at - side * 1.5, top - 1.), 2., claw);
    }
}

/// Draws in a 96 x 96 space with the origin at the top left. level is how loud the person
/// is, from 0 to 1, and time is in seconds.
pub fn draw(mood: i32, level: f64, time: f64) {
    let (fur, dark, face, ink) = (shade(0xA58467), shade(0x6A4B37), shade(0xF0DFC4), shade(0x2B1D16));
    let (accent, white) = (mood_color(mood), NSColor::whiteColor());
    let asleep = mood == ASLEEP || mood == PAUSED;
    let sway = (time * if asleep { 0.9 } else { 1.8 }).sin() * if asleep { 2.5 } else { 4. };

    // The glow says what it's doing, and how loud the person is.
    let pulse = if mood == LISTENING { level * 20. } else { (time * 3.).sin() * if asleep { 0. } else { 2. } };
    oval(48., 55., 74. + pulse, 74. + pulse, &accent.colorWithAlphaComponent(if asleep { 0.16 } else { 0.30 }));

    // The branch stays put while the sloth swings from it.
    curve((5., 14.), (30., 11.), (62., 17.), (91., 12.), 6., &shade(0x7B5B3A));
    turned(88., 13., 20. + sway * 2., || oval(6., -4., 13., 7., &shade(0x5FA55A)));

    turned(48., 14., sway, || {
        // From here on the origin is where it hangs.
        let back = NSAffineTransform::transform();
        back.translateXBy_yBy(-48., -14.);
        back.concat();

        arm(-1., 0., &fur, &ink);
        if mood == ASKING {
            let wave = (time * 7.).sin() * 5.;
            curve((69., 62.), (80., 60.), (86., 50.), (86. + wave, 36.), 10., &fur);
        } else {
            let busy = if mood == ACTING { (time * 9.).sin().max(0.) * 7. } else { 0. };
            arm(1., busy, &fur, &ink);
        }
        oval(48., 58., 62., 54., &fur);
        // A tuft that won't lie flat.
        curve((46., 34.), (44., 28.), (42., 27.), (39., 28.), 3., &fur);
        curve((49., 34.), (50., 27.), (53., 25.), (56., 27.), 3., &fur);
        oval(48., 60., 49., 38., &face);
        for side in [-1., 1.] {
            turned(48. + side * 13., 57., side * 24., || oval(side, 1., 19., 12., &dark));
            oval(48. + side * 17., 69., 7., 4., &shade(0xE88F86).colorWithAlphaComponent(0.55));
        }

        let blink = !asleep && time % 4.3 > 4.15;
        for side in [-1., 1.] {
            let (x, y) = (48. + side * 12., 57.);
            if asleep || blink {
                curve((x - 4., y), (x - 2., y + 3.), (x + 2., y + 3.), (x + 4., y), 2., &face);
                continue;
            }
            let size = if mood == ASKING { 11. } else { 9. };
            let (dx, dy) = match mood {
                THINKING => (1.5, -1.8),
                ACTING => ((time * 2.4).sin() * 2., 1.),
                _ => (0., 0.),
            };
            oval(x, y, size, size, &white);
            oval(x + dx, y + dy, size * 0.66, size * 0.66, &ink);
            oval(x + dx + 1.2, y + dy - 1.4, 2.2, 2.2, &white);
        }

        oval(48., 65., 9., 6., &ink);
        if mood == SPEAKING {
            oval(48., 73., 9., 3. + (time * 11.).sin().abs() * 6., &shade(0x8E3B3B));
        } else {
            let smile = if asleep { 1.5 } else { 4. };
            curve((40., 71.), (43., 71. + smile), (53., 71. + smile), (56., 71.), 2., &ink);
        }

        if mood == LISTENING {
            // Headphones on: it hears you.
            curve((17., 56.), (18., 22.), (78., 22.), (79., 56.), 4.5, &ink);
            accent.setFill();
            for side in [-1., 1.] {
                rounded(48. + side * 31. - 5.5, 49., 11., 19., 5.);
            }
        }
    });

    match mood {
        ASLEEP => {
            for index in 0..3 {
                let rise = (time * 0.35 + index as f64 / 3.) % 1.;
                let color = shade(0x7A8CA8).colorWithAlphaComponent(1. - rise * 0.8);
                letter("z", 70. + rise * 12., 42. - rise * 22., 9. + rise * 6., &color);
            }
        }
        PAUSED => {
            accent.setFill();
            rounded(76., 26., 5., 15., 2.);
            rounded(84., 26., 5., 15., 2.);
        }
        THINKING => {
            for dot in 0..3 {
                let dot = dot as f64;
                oval(72. + dot * 8., 30. - (time * 6. - dot).sin().max(0.) * 5., 5.5, 5.5, &accent);
            }
        }
        ASKING => letter("?", 0., 22., 22., &accent),
        LISTENING => {
            accent.setFill();
            for bar in 0..4 {
                let bar = bar as f64;
                let height = 3. + level * 15. * (0.55 + 0.45 * (time * 12. + bar * 1.7).sin());
                rounded(37. + bar * 6., 92. - height, 4., height, 2.);
            }
        }
        _ => {}
    }
}
