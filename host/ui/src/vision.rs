//! Recognizes visible text, on this Mac, in apps that draw their own controls.
use crate::put;
use objc2::rc::autoreleasepool;
use objc2::runtime::AnyObject;
use objc2::AnyThread;
use objc2_foundation::{ns_string, NSArray, NSData, NSDictionary, NSJSONSerialization, NSJSONWritingOptions, NSNumber, NSString};
use objc2_vision::{VNImageRequestHandler, VNRecognizeTextRequest, VNRequestTextRecognitionLevel};
use std::ffi::c_char;

/// Reads the text in a picture file. out receives JSON: a list of lines with their text
/// and their middle, x and y from 0 to 1 from the top left. 1 on success, else out says
/// what went wrong.
#[no_mangle]
pub unsafe extern "C" fn tl_read_pixels(data: *const u8, length: i32, out: *mut c_char, capacity: i32) -> i32 {
    let capacity = capacity.max(0) as usize;
    autoreleasepool(|_| match read(std::slice::from_raw_parts(data, length.max(0) as usize)) {
        Ok(json) if json.len() < capacity => {
            put(out, capacity, &json);
            1
        }
        Ok(_) => {
            put(out, capacity, "Too much text in this window");
            0
        }
        Err(problem) => {
            put(out, capacity, &problem);
            0
        }
    })
}

unsafe fn read(picture: &[u8]) -> Result<String, String> {
    let picture = NSData::with_bytes(picture);
    let handler = VNImageRequestHandler::initWithData_options(VNImageRequestHandler::alloc(), &picture, &NSDictionary::new());
    let request = VNRecognizeTextRequest::new();
    request.setRecognitionLevel(VNRequestTextRecognitionLevel::Fast);
    request.setUsesLanguageCorrection(false);
    handler.performRequests_error(&NSArray::from_slice(&[&***request])).map_err(|problem| problem.localizedDescription().to_string())?;

    let mut lines = Vec::new();
    for item in request.results().iter().flatten() {
        let Some(text) = item.topCandidates(1).firstObject().map(|text| text.string()) else { continue };
        if text.length() == 0 {
            continue;
        }
        let area = item.boundingBox();
        let x = NSNumber::new_f64(area.origin.x + area.size.width / 2.);
        let y = NSNumber::new_f64(1. - (area.origin.y + area.size.height / 2.));
        let keys: [&NSString; 3] = [ns_string!("text"), ns_string!("x"), ns_string!("y")];
        lines.push(NSDictionary::<NSString, AnyObject>::from_slices(&keys, &[&**text, &***x, &***y]));
    }
    let lines = NSArray::from_retained_slice(&lines);
    let json = NSJSONSerialization::dataWithJSONObject_options_error(&lines, NSJSONWritingOptions::empty());
    Ok(String::from_utf8_lossy(&json.map_err(|problem| problem.localizedDescription().to_string())?.to_vec()).into_owned())
}
