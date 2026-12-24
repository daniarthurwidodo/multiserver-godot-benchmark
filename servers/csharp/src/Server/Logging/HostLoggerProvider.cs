using Microsoft.Extensions.Logging;

namespace MpBench.Logging;

// Sends the warnings and errors of ASP.NET Core to the same JSON lines. Lower levels stay off.
public sealed class HostLoggerProvider : ILoggerProvider
{
    public ILogger CreateLogger(string categoryName) => new HostLogger(categoryName);

    public void Dispose()
    {
    }

    private sealed class HostLogger(string category) : ILogger
    {
        public IDisposable? BeginScope<TState>(TState state) where TState : notnull => null;

        public bool IsEnabled(LogLevel logLevel) => logLevel >= LogLevel.Warning && logLevel != LogLevel.None;

        public void Log<TState>(LogLevel logLevel, EventId eventId, TState state, Exception? exception, Func<TState, Exception?, string> formatter)
        {
            if (!IsEnabled(logLevel)) return;
            var level = logLevel == LogLevel.Warning ? Level.Warn : Level.Error;
            object?[] fields = exception is null ? ["category", category] : ["category", category, "error", exception.Message];
            MpBench.Logging.Log.Write(level, formatter(state, exception), fields);
        }
    }
}
