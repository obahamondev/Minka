import AppKit
import CryptoKit
import Darwin
import Foundation

enum Startup: Error {
    case invalid, occupied, compiler, controller, timeout, workspace
}

enum CheckMode: String {
    case exercise = "--rehearse"
    case resume = "--check-resume"
    case fresh = "--check-fresh"
}

private func secureDirectory(_ url: URL, create: Bool = false) throws {
    if create && mkdir(url.path, 0o700) != 0 && errno != EEXIST { throw Startup.workspace }
    var entry = stat()
    guard lstat(url.path, &entry) == 0, (entry.st_mode & S_IFMT) == S_IFDIR,
          entry.st_uid == getuid(), entry.st_mode & 0o077 == 0 else { throw Startup.workspace }
}

struct Pins: Decodable {
    let controller: String
    let desktop: String
    let binary: String
    let guardian: String
}

// Startup and shutdown are serialized on Studio.io. Only immutable paths and
// the finished preparation are observed on the main queue.
final class LocalRuntime: @unchecked Sendable {
    let fm = FileManager.default
    let root: URL
    let mode: CheckMode?
    let work: URL
    let state: URL
    var process: Process?
    private var channel: Pipe?
    private var ownership: Int32 = -1
    private var stopped = false
    private let mutex = NSLock()
    private(set) var build: Pins?
    private var scratch: URL?

    init() throws {
        let args = Array(CommandLine.arguments.dropFirst())
        let temp = FileManager.default.temporaryDirectory.resolvingSymlinksInPath()
        if args.count == 2, let test=CheckMode(rawValue:args[0]),
           let nonce=UUID(uuidString:args[1]), nonce.uuidString == args[1] {
            mode=test
            // A QA argument is never interpreted as a filesystem path.
            root=temp.appendingPathComponent("Minka-Check-" + nonce.uuidString, isDirectory:true)
            if mode == .exercise || mode == .fresh {
                guard mkdir(root.path,0o700)==0 else { throw Startup.workspace }
            }
        } else {
            guard !args.contains(where: { CheckMode(rawValue:$0) != nil }) else { throw Startup.invalid }
            mode=nil
            root=try FileManager.default.url(for:.applicationSupportDirectory,in:.userDomainMask,
                                            appropriateFor:nil,create:true).appendingPathComponent("Minka Studio",isDirectory:true)
        }
        work=temp.appendingPathComponent("Minka-Run-"+UUID().uuidString,isDirectory:true)
        state=root.appendingPathComponent("Workspace",isDirectory:true)
        try secureDirectory(root,create: mode == nil)
        ownership = open(root.path, O_NOFOLLOW | O_DIRECTORY | O_CLOEXEC | O_RDONLY)
        guard ownership >= 0 else { throw Startup.workspace }
        guard flock(ownership,LOCK_EX | LOCK_NB)==0 else { throw Startup.occupied }
        if mode == .resume {
            try secureDirectory(state)
            guard fm.fileExists(atPath:state.appendingPathComponent("journal.sqlite").path) else { throw Startup.workspace }
        }
    }

    deinit { if ownership >= 0 { close(ownership) } }

    private func verified(_ url:URL, _ expected:String) throws -> URL {
        var st=stat()
        guard lstat(url.path,&st)==0, (st.st_mode & S_IFMT) == S_IFREG, st.st_size>0, st.st_size < 150_000_000,
              st.st_mode & 0o022 == 0 else { throw Startup.invalid }
        let bytes=try Data(contentsOf:url,options:.mappedIfSafe)
        let actual=SHA256.hash(data:bytes).map { String(format:"%02x",$0) }.joined()
        guard actual==expected else { throw Startup.invalid }
        return url
    }

    private func existing(_ name:String, root:URL) -> URL { root.appendingPathComponent(name) }

    // No caller-supplied executable, host configuration, auth profile or shell script.
    private func launch(_ file:URL, _ args:[String], input:Pipe?) throws -> Process {
        let task=Process()
        task.executableURL=file
        task.currentDirectoryURL=work
        task.arguments=args
        task.environment=["HOME":work.path, "TMPDIR":work.path, "LANG":"en_US.UTF-8",
                          "PATH":work.path + "/go/bin:/usr/bin:/bin:/usr/sbin:/sbin",
                          "GOPROXY":"off","GOENV":"off","GOTELEMETRY":"off","GOTOOLCHAIN":"local","GOSUMDB":"off"]
        task.standardInput=input as Any? ?? FileHandle.nullDevice
        task.standardOutput=FileHandle.nullDevice
        task.standardError=FileHandle.nullDevice
        mutex.lock()
        defer { mutex.unlock() }
        guard !stopped else { throw Startup.invalid }
        try task.run()
        channel=input
        process=task
        return task
    }

    func prepare() throws -> Launch {
        guard let resources=Bundle.main.resourceURL, mkdir(work.path,0o700)==0 else { throw Startup.workspace }
        scratch=work
        try secureDirectory(work)
        let pins=try JSONDecoder().decode(Pins.self,from:Data(contentsOf:existing("Runtime.json",root:resources)))
        let helpers=Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers")
        _=try verified(existing("minka",root:helpers),pins.binary)
        let guardian=try verified(existing("MinkaGuardian",root:helpers),pins.guardian)
        let compiler=try verified(existing("go.tar.gz",root:resources),
                     "8b4ad658d0e26c675a8ea1577dd19720e0abaa71d1b74745fb780e271889674d")
        build=pins
        let unpack=try launch(URL(fileURLWithPath:"/usr/bin/tar"),["-xzf",compiler.path,"-C",work.path],input:nil)
        let unpackEnd=ProcessInfo.processInfo.systemUptime+40
        while unpack.isRunning {
            if ProcessInfo.processInfo.systemUptime > unpackEnd { throw Startup.timeout }
            Thread.sleep(forTimeInterval:0.08)
        }
        guard unpack.terminationStatus==0 else { throw Startup.compiler }
        let once=existing("connection",root:work)
        let job=try launch(guardian, [state.path,once.path],input:Pipe())
        let until=ProcessInfo.processInfo.systemUptime+20
        while job.isRunning {
            if ProcessInfo.processInfo.systemUptime > until { throw Startup.timeout }
            if fm.fileExists(atPath:once.path) {
                var st=stat()
                guard lstat(once.path,&st)==0, (st.st_mode & S_IFMT)==S_IFREG,
                    st.st_uid==getuid(), st.st_mode & 0o077 == 0,
                    st.st_size>0, st.st_size<8192 else { throw Startup.invalid }
                let data=try Data(contentsOf:once)
                try fm.removeItem(at:once)
                return try JSONDecoder().decode(Launch.self,from:data)
            }
            Thread.sleep(forTimeInterval:0.08)
        }
        throw Startup.controller
    }

    func shutdown() -> Bool {
        mutex.lock()
        stopped=true
        let job=process, pipe=channel
        mutex.unlock()
        if let pipe=pipe {
            try? pipe.fileHandleForWriting.close()
        } else if job?.isRunning == true {
            job?.terminate()
        }
        job?.waitUntilExit()
        if let spot=scratch, spot == work, (try? secureDirectory(spot)) != nil {
            try? fm.removeItem(at:spot)
            scratch=nil
        }
        return job == nil || job?.terminationStatus==0
    }

    // Per-controller storage avoids mutating a workspace sealed by a different binary.
    // A reset is an archive and runs only after confirmed shutdown.
    func archive() throws {
        guard stopped, process?.isRunning==false, mode==nil else { throw Startup.invalid }
        try secureDirectory(state)
        let target=root.appendingPathComponent("Archive-"+UUID().uuidString)
        try fm.moveItem(at:state,to:target)
        close(ownership)
        ownership = -1
    }
}
