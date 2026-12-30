import Foundation
import ImageIO
import CoreGraphics
import UniformTypeIdentifiers

// Writes the pictures of core/testdata/image with ImageIO: swift photos.swift <folder>
let out = URL(fileURLWithPath: CommandLine.arguments[1])

func picture(_ width: Int, _ height: Int) -> CGImage {
    let space = CGColorSpaceCreateDeviceRGB()
    let ctx = CGContext(data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: 0, space: space,
                        bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)!
    ctx.setFillColor(CGColor(red: 0.2, green: 0.5, blue: 0.8, alpha: 1))
    ctx.fill(CGRect(x: 0, y: 0, width: width, height: height))
    ctx.setFillColor(CGColor(red: 0.9, green: 0.6, blue: 0.1, alpha: 1))
    ctx.fill(CGRect(x: 0, y: 0, width: width / 2, height: height / 2))
    return ctx.makeImage()!
}

func write(_ name: String, _ type: String, _ image: CGImage, _ properties: [CFString: Any]) {
    let url = out.appendingPathComponent(name)
    guard let dest = CGImageDestinationCreateWithURL(url as CFURL, type as CFString, 1, nil) else {
        print("cannot write \(name)"); return
    }
    CGImageDestinationAddImage(dest, image, properties as CFDictionary)
    print(name, CGImageDestinationFinalize(dest))
}

let shot: [CFString: Any] = [
    kCGImagePropertyExifDateTimeOriginal: "2019:05:17 14:03:05",
    kCGImagePropertyExifDateTimeDigitized: "2019:05:17 14:03:06",
    kCGImagePropertyExifExposureTime: 0.004,
    kCGImagePropertyExifFNumber: 2.8,
    kCGImagePropertyExifISOSpeedRatings: [400],
    kCGImagePropertyExifFocalLength: 50.0,
    kCGImagePropertyExifLensModel: "RF50mm F1.8 STM",
    kCGImagePropertyExifOffsetTimeOriginal: "+09:00",
]
let camera: [CFString: Any] = [
    kCGImagePropertyTIFFMake: "Canon", kCGImagePropertyTIFFModel: "Canon EOS R5", kCGImagePropertyTIFFArtist: "Ana Souza",
]
let place: [CFString: Any] = [
    kCGImagePropertyGPSLatitude: 23.55052, kCGImagePropertyGPSLatitudeRef: "S",
    kCGImagePropertyGPSLongitude: 46.63331, kCGImagePropertyGPSLongitudeRef: "W",
]
let words: [CFString: Any] = [
    kCGImagePropertyIPTCObjectName: "Praça da Sé", kCGImagePropertyIPTCKeywords: ["são paulo", "praça"],
    kCGImagePropertyIPTCByline: ["Ana Souza"], kCGImagePropertyIPTCStarRating: 4,
]
let whole: [CFString: Any] = [
    kCGImagePropertyExifDictionary: shot, kCGImagePropertyTIFFDictionary: camera,
    kCGImagePropertyGPSDictionary: place, kCGImagePropertyIPTCDictionary: words,
]
// A phone held upright: the picture is stored lying down, and says so.
let upright: [CFString: Any] = [
    kCGImagePropertyOrientation: 6,
    kCGImagePropertyExifDictionary: [kCGImagePropertyExifDateTimeOriginal: "2021:12:31 23:59:58"],
    kCGImagePropertyTIFFDictionary: [kCGImagePropertyTIFFMake: "Apple", kCGImagePropertyTIFFModel: "iPhone 15 Pro"],
]
// A scan: no date of a shot, only when the file was made.
let scan: [CFString: Any] = [
    kCGImagePropertyExifDictionary: [kCGImagePropertyExifDateTimeDigitized: "2001:02:03 04:05:06"],
]

let image = picture(32, 24)
write("imageio.jpg", "public.jpeg", image, whole)
write("imageio-upright.jpg", "public.jpeg", image, upright)
write("imageio-scan.jpg", "public.jpeg", image, scan)
write("imageio-plain.jpg", "public.jpeg", image, [:])
write("imageio.tif", "public.tiff", image, whole)
write("imageio-upright.tif", "public.tiff", image, upright)
write("imageio.png", "public.png", image, whole)
write("imageio-plain.png", "public.png", image, [:])
write("imageio.heic", "public.heic", picture(64, 48), whole)
write("imageio-upright.heic", "public.heic", picture(64, 48), upright)
write("imageio.avif", "public.avif", picture(64, 48), whole)
write("imageio.gif", "com.compuserve.gif", picture(33, 21), [:])
write("imageio.bmp", "com.microsoft.bmp", picture(33, 21), [:])
write("imageio.psd", "com.adobe.photoshop-image", picture(33, 21), [:])
