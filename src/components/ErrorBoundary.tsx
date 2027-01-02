import { Component, type ErrorInfo, type ReactNode } from 'react';

interface ErrorBoundaryProps {
  children: ReactNode;
  inline?: boolean;
  sectionLabel?: string;
}

interface ErrorBoundaryState {
  hasError: boolean;
  errorMessage: string;
}

export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
  public override state: ErrorBoundaryState = {
    hasError: false,
    errorMessage: '',
  };

  public static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return {
      hasError: true,
      errorMessage: error.message || 'An unexpected interface error occurred.',
    };
  }

  public override componentDidCatch(error: Error, info: ErrorInfo): void {
    console.error('SparkVE-HyperVisor UI error boundary caught an exception:', error, info.componentStack);
  }

  private handleReset = (): void => {
    this.setState({ hasError: false, errorMessage: '' });
  };

  private handleReload = (): void => {
    window.location.reload();
  };

  public override render(): ReactNode {
    if (this.state.hasError) {
      const heading = this.props.sectionLabel
        ? `Unable to render ${this.props.sectionLabel}`
        : 'SparkVE-HyperVisor encountered an unexpected display error';
      const card = (
        <div className="max-w-md w-full rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-6 shadow-lg space-y-4">
          <h1 className="text-lg font-semibold">{heading}</h1>
          <p className="text-sm text-slate-600 dark:text-slate-400">
            {this.state.errorMessage}
          </p>
          <div className="flex flex-wrap gap-2">
            {this.props.inline && (
              <button
                type="button"
                onClick={this.handleReset}
                className="px-4 py-2 text-sm font-medium rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 transition-colors cursor-pointer"
              >
                Try Again
              </button>
            )}
            <button
              type="button"
              onClick={this.handleReload}
              className="px-4 py-2 text-sm font-medium rounded-lg bg-blue-600 hover:bg-blue-700 text-white transition-colors cursor-pointer"
            >
              Reload Dashboard
            </button>
          </div>
        </div>
      );
      if (this.props.inline) {
        return (
          <div className="py-12 flex items-center justify-center p-6 text-slate-900 dark:text-slate-100" role="alert">
            {card}
          </div>
        );
      }
      return (
        <div className="min-h-dvh flex items-center justify-center bg-slate-50 dark:bg-[#0B1016] text-slate-900 dark:text-slate-100 p-6">
          {card}
        </div>
      );
    }

    return this.props.children;
  }
}
