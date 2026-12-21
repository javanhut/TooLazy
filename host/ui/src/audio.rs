//! Recording and playing raw audio at the same time, for models that take and give sound.
//! One engine does both, so macOS can take what we play out of what we record. Everything
//! is one channel of 16-bit samples, RATE a second.
use crate::{put, Passed};
use block2::RcBlock;
use objc2::rc::{autoreleasepool, Retained};
use objc2::runtime::Bool;
use objc2::{msg_send, AnyThread};
use objc2_av_foundation::{AVAuthorizationStatus, AVCaptureDevice, AVMediaTypeAudio};
use objc2_avf_audio::{
    AVAudioBuffer, AVAudioCommonFormat, AVAudioConverter, AVAudioConverterInputStatus, AVAudioEngine, AVAudioEngineManualRenderingMode,
    AVAudioFormat, AVAudioPCMBuffer, AVAudioPlayerNode, AVAudioPlayerNodeCompletionCallbackType, AVAudioTime,
};
use objc2_foundation::{NSArray, NSError, NSNumber};
use std::cell::Cell;
use std::ffi::c_char;
use std::ptr::{null_mut, NonNull};
use std::sync::{mpsc, Mutex, MutexGuard};

const RATE: f64 = 24000.;
/// Half a minute. If nobody collects it, the oldest goes first.
const MOST_RECORDED: usize = RATE as usize * 30;
/// Playback is counted in pieces this long, so this is how exact it is.
const PIECE: usize = RATE as usize / 25;
const RENDERED: usize = 4096;

struct Running {
    engine: Retained<AVAudioEngine>,
    player: Option<Retained<AVAudioPlayerNode>>,
    records: bool,
}
struct Audio {
    running: Option<Running>,
    recorded: Vec<i16>,
    played: i64,
    queued: i64,
    /// Counts flushes: stopping the player reports everything queued as played.
    flushes: usize,
}
static AUDIO: Mutex<Passed<Audio>> = Mutex::new(Passed(Audio { running: None, recorded: Vec::new(), played: 0, queued: 0, flushes: 0 }));

fn audio() -> MutexGuard<'static, Passed<Audio>> {
    AUDIO.lock().unwrap()
}

impl Audio {
    /// Counts from nothing again, ignoring what's still queued.
    fn restart(&mut self) {
        self.flushes += 1;
        self.played = 0;
        self.queued = 0;
    }
}

/// Whether the person allowed the microphone, without asking them: 0 not asked yet,
/// 1 denied or restricted, 2 allowed.
#[no_mangle]
pub unsafe extern "C" fn tl_microphone_permission() -> i32 {
    match AVCaptureDevice::authorizationStatusForMediaType(AVMediaTypeAudio.unwrap()) {
        AVAuthorizationStatus::NotDetermined => 0,
        AVAuthorizationStatus::Authorized => 2,
        _ => 1,
    }
}

/// Has macOS ask the person. Returns at once.
#[no_mangle]
pub unsafe extern "C" fn tl_request_microphone() {
    AVCaptureDevice::requestAccessForMediaType_completionHandler(AVMediaTypeAudio.unwrap(), &RcBlock::new(|_: Bool| {}));
}

/// Has macOS ask for the microphone if it hasn't yet, and waits for the answer.
unsafe fn may_record() -> bool {
    let (send, wait) = mpsc::channel();
    let answered = RcBlock::new(move |allowed: Bool| {
        let _ = send.send(allowed.as_bool());
    });
    AVCaptureDevice::requestAccessForMediaType_completionHandler(AVMediaTypeAudio.unwrap(), &answered);
    wait.recv().unwrap_or(false)
}

unsafe fn play_format() -> Retained<AVAudioFormat> {
    AVAudioFormat::initStandardFormatWithSampleRate_channels(AVAudioFormat::alloc(), RATE, 1).expect("a plain format")
}

unsafe fn record(buffer: NonNull<AVAudioPCMBuffer>, converter: &AVAudioConverter) {
    let from = buffer.as_ref();
    let format = converter.outputFormat();
    let room = (from.frameLength() as f64 * format.sampleRate() / from.format().sampleRate()) as u32 + 32;
    let Some(out) = AVAudioPCMBuffer::initWithPCMFormat_frameCapacity(AVAudioPCMBuffer::alloc(), &format, room) else { return };
    let given = Cell::new(false);
    let input = RcBlock::new(move |_wanted: u32, status: NonNull<AVAudioConverterInputStatus>| -> *mut AVAudioBuffer {
        if given.replace(true) {
            status.write(AVAudioConverterInputStatus::NoDataNow);
            return null_mut();
        }
        status.write(AVAudioConverterInputStatus::HaveData);
        buffer.as_ptr() as *mut AVAudioBuffer
    });
    converter.convertToBuffer_error_withInputFromBlock(&out, None, RcBlock::as_ptr(&input));
    let (samples, length) = (out.int16ChannelData(), out.frameLength() as usize);
    if samples.is_null() || length == 0 {
        return;
    }
    let mut audio = audio();
    let recorded = &mut audio.0.recorded;
    recorded.extend_from_slice(std::slice::from_raw_parts((*samples).as_ptr(), length));
    let extra = recorded.len().saturating_sub(MOST_RECORDED);
    recorded.drain(..extra);
}

#[no_mangle]
pub unsafe extern "C" fn tl_audio_stop() {
    let running = {
        let mut audio = audio();
        audio.0.restart();
        audio.0.recorded.clear();
        audio.0.running.take()
    };
    let Some(Running { engine, player, records }) = running else { return };
    autoreleasepool(|_| {
        if records {
            engine.inputNode().removeTapOnBus(0);
        }
        if let Some(player) = &player {
            player.stop();
        }
        engine.stop();
        if records && player.is_some() {
            let _ = engine.inputNode().setVoiceProcessingEnabled_error(false);
        }
    })
}

/// Builds an engine for input, output or both, and hands it over once it runs. Returns
/// whether what we play is kept out of what we record.
unsafe fn start(microphone: bool, playback: bool, offline: bool) -> Result<bool, String> {
    tl_audio_stop();
    let said = |problem: Retained<NSError>| problem.localizedDescription().to_string();
    let engine = AVAudioEngine::new();
    let mut cancels_echo = true;
    if offline {
        let mode = AVAudioEngineManualRenderingMode::Offline;
        engine.enableManualRenderingMode_format_maximumFrameCount_error(mode, &play_format(), RENDERED as u32).map_err(said)?;
    }
    if microphone {
        let input = engine.inputNode();
        if playback {
            cancels_echo = input.setVoiceProcessingEnabled_error(true).is_ok();
        }
        let format = input.outputFormatForBus(0);
        if format.sampleRate() <= 0. || format.channelCount() == 0 {
            return Err("there is no microphone".into());
        }
        let wanted = AVAudioFormat::initWithCommonFormat_sampleRate_channels_interleaved(
            AVAudioFormat::alloc(),
            AVAudioCommonFormat::PCMFormatInt16,
            RATE,
            1,
            true,
        );
        let converter = wanted.and_then(|wanted| AVAudioConverter::initFromFormat_toFormat(AVAudioConverter::alloc(), &format, &wanted));
        let converter = converter.ok_or("the microphone's format isn't supported")?;
        // Echo cancellation can deliver many channels; the first is the cleaned-up one.
        converter.setChannelMap(&NSArray::from_retained_slice(&[NSNumber::new_i32(0)]));
        let tap = RcBlock::new(move |buffer: NonNull<AVAudioPCMBuffer>, _when: NonNull<AVAudioTime>| {
            autoreleasepool(|_| record(buffer, &converter));
        });
        let size = (format.sampleRate() / 50.) as u32;
        input.installTapOnBus_bufferSize_format_block(0, size, Some(&format), RcBlock::as_ptr(&tap));
    }
    let player = playback.then(|| {
        let player = AVAudioPlayerNode::new();
        engine.attachNode(&player);
        engine.connect_to_format(&player, &engine.mainMixerNode(), Some(&play_format()));
        player
    });
    engine.prepare();
    if let Err(problem) = engine.startAndReturnError() {
        if microphone {
            engine.inputNode().removeTapOnBus(0);
        }
        return Err(said(problem));
    }
    if let Some(player) = &player {
        player.play();
    }
    audio().0.running = Some(Running { engine, player, records: microphone });
    Ok(cancels_echo)
}

/// microphone: 1 to record too, asking for permission if needed. 0 is failure, and error
/// says why; 1 is started; 2 is started, but the microphone may pick up what is played.
/// Starting again with another choice replaces the first.
#[no_mangle]
pub unsafe extern "C" fn tl_audio_start(microphone: i32, playback: i32, error: *mut c_char, capacity: i32) -> i32 {
    autoreleasepool(|_| {
        let started = if microphone != 0 && !may_record() {
            Err("macOS hasn't granted Microphone access to the app that started toolazy".into())
        } else {
            start(microphone != 0, playback != 0, false)
        };
        match started {
            Ok(true) => 1,
            Ok(false) => 2,
            Err(reason) => {
                put(error, capacity.max(0) as usize, &reason);
                0
            }
        }
    })
}

/// Plays into memory instead of the loudspeaker, for tests.
#[no_mangle]
pub unsafe extern "C" fn tl_audio_start_offline() -> i32 {
    autoreleasepool(|_| start(false, true, true).is_ok() as i32)
}

/// Takes up to capacity recorded samples and returns how many.
#[no_mangle]
pub unsafe extern "C" fn tl_audio_read(out: *mut i16, capacity: i32) -> i32 {
    if out.is_null() || capacity <= 0 {
        return 0;
    }
    let mut audio = audio();
    // Plugging in headphones stops the engine; starting it again is enough.
    if let Some(Running { engine, player, records: true }) = &audio.0.running {
        if !engine.isRunning() && engine.startAndReturnError().is_ok() {
            if let Some(player) = player {
                player.play();
            }
        }
    }
    let count = audio.0.recorded.len().min(capacity as usize);
    std::ptr::copy_nonoverlapping(audio.0.recorded.as_ptr(), out, count);
    audio.0.recorded.drain(..count);
    count as i32
}

/// Queues samples to play.
#[no_mangle]
pub unsafe extern "C" fn tl_audio_play(samples: *const i16, count: i32) {
    if samples.is_null() || count <= 0 {
        return;
    }
    let (player, flush) = {
        let mut audio = audio();
        let Some(player) = audio.0.running.as_ref().and_then(|running| running.player.clone()) else { return };
        audio.0.queued += count as i64;
        (player, audio.0.flushes)
    };
    autoreleasepool(|_| {
        let format = play_format();
        for samples in std::slice::from_raw_parts(samples, count as usize).chunks(PIECE) {
            let length = samples.len();
            let piece = AVAudioPCMBuffer::initWithPCMFormat_frameCapacity(AVAudioPCMBuffer::alloc(), &format, length as u32);
            let Some(piece) = piece else { return };
            piece.setFrameLength(length as u32);
            let into = std::slice::from_raw_parts_mut((*piece.floatChannelData()).as_ptr(), length);
            for (into, sample) in into.iter_mut().zip(samples) {
                *into = *sample as f32 / 32768.;
            }
            let heard = RcBlock::new(move |_: AVAudioPlayerNodeCompletionCallbackType| {
                let mut audio = audio();
                if audio.0.flushes == flush {
                    audio.0.played += length as i64;
                }
            });
            let when = AVAudioPlayerNodeCompletionCallbackType::DataPlayedBack;
            player.scheduleBuffer_completionCallbackType_completionHandler(&piece, when, RcBlock::as_ptr(&heard));
        }
    })
}

/// How many of the samples queued since the last flush have been heard, and how many were
/// queued.
#[no_mangle]
pub unsafe extern "C" fn tl_audio_position(played: *mut i64, queued: *mut i64) {
    let audio = audio();
    *played = audio.0.played;
    *queued = audio.0.queued;
}

/// Stops playing and forgets what's queued.
#[no_mangle]
pub unsafe extern "C" fn tl_audio_flush() {
    let player = {
        let mut audio = audio();
        audio.0.restart();
        audio.0.running.as_ref().and_then(|running| running.player.clone())
    };
    // Not while holding the lock: this waits for handlers that want it.
    if let Some(player) = player {
        autoreleasepool(|_| {
            player.stop();
            player.play();
        })
    }
}

/// Renders count samples of what would be played. 1 on success.
#[no_mangle]
pub unsafe extern "C" fn tl_audio_render(out: *mut i16, count: i32) -> i32 {
    let Some(engine) = audio().0.running.as_ref().map(|running| running.engine.clone()) else { return 0 };
    autoreleasepool(|_| {
        let buffer = AVAudioPCMBuffer::initWithPCMFormat_frameCapacity(AVAudioPCMBuffer::alloc(), &play_format(), RENDERED as u32);
        let Some(buffer) = buffer else { return 0 };
        let (mut at, count) = (0, count.max(0) as usize);
        while at < count {
            let wanted = RENDERED.min(count - at) as u32;
            let status: isize = msg_send![&engine, renderOffline: wanted, toBuffer: &*buffer, error: null_mut::<*mut NSError>()];
            let length = (buffer.frameLength() as usize).min(count - at);
            if status != 0 || length == 0 {
                return 0;
            }
            let from = std::slice::from_raw_parts((*buffer.floatChannelData()).as_ptr(), length);
            for (index, sample) in from.iter().enumerate() {
                *out.add(at + index) = (sample.clamp(-1., 1.) * 32767.) as i16;
            }
            at += length;
        }
        1
    })
}
